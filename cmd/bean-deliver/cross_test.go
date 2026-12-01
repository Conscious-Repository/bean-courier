//go:build cross

package main

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

// TestCross is step 4 of the scope's order of the build: trial 1's
// receive reads what this client's send sent, and this client's receive
// reads what trial 1's send sent, through this repository's host on
// loopback. It takes the functions of bean's examples/delivery/run.sh as
// they are, as tools/nak.sh does. It needs nak, curl and bean beside this
// repository, so CI does not run it: make cross does.
//
// This client speaks only TLS, and run.sh's nak on macOS takes no root
// of a test. So run.sh speaks plain ws and http to the host, as trial 1
// does on loopback, and this client speaks through a small end of TLS
// before the same host. An AUTH names the address that the host gives
// out. So the host starts with run.sh's address while run.sh reads, and
// starts again on the same state with the address of TLS while this
// client reads. The keys are made up, and each package is random bytes
// after an age header.
func TestCross(t *testing.T) {
	runSh := os.Getenv("BEAN_RUN")
	if runSh == "" {
		t.Skip("BEAN_RUN names bean's examples/delivery/run.sh")
	}
	if _, err := os.Stat(runSh); err != nil {
		t.Fatalf("BEAN_RUN names no file: %s", runSh)
	}
	for _, tool := range []string{"nak", "curl", "python3", "bash"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("needs %s", tool)
		}
	}
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "bean-courier")
	if out, err := exec.Command("go", "build", "-C", "../..", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("the host was not built: %v\n%s", err, out)
	}
	roots, cfg := testCert(t)
	front, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { front.Close() })
	tlsAddr := front.Addr().String()
	hostAddr := freePort(t)
	go endOfTLS(front, hostAddr)
	secret := madeUpSecretOf(t)
	secretFile := filepath.Join(tmp, "secret")
	os.WriteFile(secretFile, []byte(secret+"\n"), 0o600)
	state := filepath.Join(tmp, "state")
	hostLog := &safeBuf{}
	var host *exec.Cmd
	start := func(public string) {
		host = exec.Command(bin, "-listen", hostAddr, "-public", public, "-secret-file", secretFile, "-state", state)
		host.Stdout, host.Stderr = hostLog, hostLog
		if err := host.Start(); err != nil {
			t.Fatal(err)
		}
		waitFor403(t, "http://"+hostAddr+"/", hostLog)
	}
	stop := func() { host.Process.Signal(syscall.SIGTERM); host.Wait() }
	t.Cleanup(func() {
		if host.ProcessState == nil {
			stop()
		}
	})
	plainRelay, plainHost := "ws://"+hostAddr+"/"+secret, "http://"+hostAddr+"/"+secret

	// This client's person, and trial 1's, whose delivery key is a file
	// of hex digits as run.sh keeps it.
	goer := newPerson(t)
	goer.roots, goer.secrets = roots, []string{secret}
	goer.must([]string{testPass, testPass}, "init")
	goer.must([]string{"wss://" + tlsAddr + "/" + secret, testPass}, "host")
	goerPub := strings.TrimSpace(string(sealedFile(t, filepath.Join(goer.dir, pubFile))))
	goerWords := "able baker charlie delta echo foxtrot golf hotel"
	trialWords := "india juliet kilo lima mike november oscar papa"
	trial := filepath.Join(tmp, "trial")
	os.MkdirAll(trial, 0o700)
	trialSK := nostr.GeneratePrivateKey()
	trialPub, _ := nostr.GetPublicKey(trialSK)
	os.WriteFile(filepath.Join(trial, "delivery.key"), []byte(trialSK+"\n"), 0o600)
	contact := filepath.Join(tmp, "trial.contact")
	os.WriteFile(contact, append(contactFile{delivery: trialPub, address: "age1madeuptrialqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqqq"}.bytes(), '\n'), 0o600)
	goer.must([]string{trialWords, testPass}, "contact", "add", "trial", contact)

	// One way: this client sends, and run.sh's receive reads.
	start("ws://" + hostAddr)
	pkg := filepath.Join(tmp, "one.bean")
	os.WriteFile(pkg, sealedLike(4000), 0o600)
	hash := hashOf(sealedFile(t, pkg))
	goer.must([]string{testPass}, "send", "trial", pkg, shareID())
	in := filepath.Join(tmp, "trial-in")
	os.MkdirAll(in, 0o700)
	// run.sh prints its address whole. The test's log shows it with the
	// secret cut out.
	hide := func(s string) string { return strings.ReplaceAll(s, secret, "…") }
	said, err := trialRun(t, runSh, "receive", trial, plainRelay, plainHost, goerPub, goerWords, in)
	t.Logf("run.sh receive:\n%s", hide(said))
	if err != nil || !strings.Contains(said, "received "+filepath.Join(in, hash+".bean")) || !strings.Contains(said, "Packages received: 1.") {
		t.Fatalf("run.sh's receive did not read what this client sent: %v", err)
	}
	if hashOf(sealedFile(t, filepath.Join(in, hash+".bean"))) != hash {
		t.Fatal("run.sh's receive wrote other bytes")
	}

	// The other way: run.sh sends, and this client's receive reads.
	pkg2 := filepath.Join(tmp, "two.bean")
	os.WriteFile(pkg2, sealedLike(5000), 0o600)
	hash2 := hashOf(sealedFile(t, pkg2))
	said, err = trialRun(t, runSh, "send", trial, plainRelay, plainHost, goerPub, pkg2, shareID())
	t.Logf("run.sh send:\n%s", hide(said))
	if err != nil || !strings.Contains(said, "sent: 5000 bytes") {
		t.Fatalf("run.sh's send did not send: %v", err)
	}
	stop()
	start("wss://" + tlsAddr)
	out := filepath.Join(tmp, "go-in")
	os.MkdirAll(out, 0o700)
	before := goer.out.Len()
	goer.must([]string{testPass}, "receive", "-out", out)
	got := goer.out.String()[before:]
	t.Logf("this client's receive:\n%s", got)
	if !strings.Contains(got, "received: "+filepath.Join(out, hash2+".bean")) || !strings.Contains(got, `-signer "`+trialWords+`"`) {
		t.Fatal("this client's receive did not read what run.sh sent")
	}
	if hashOf(sealedFile(t, filepath.Join(out, hash2+".bean"))) != hash2 {
		t.Fatal("this client's receive wrote other bytes")
	}
	if strings.Contains(hostLog.String(), secret) {
		t.Fatal("the host's log holds the secret")
	}
}

func shareID() string {
	b := make([]byte, 32)
	rand.Read(b)
	return "sha256:" + hex.EncodeToString(b)
}

// trialRun runs one function of run.sh, send or receive, with the
// functions that it calls, taken from the file as they are.
func trialRun(t *testing.T, runSh, fn string, args ...string) (string, error) {
	script := `set -u
RUN=$1; FN=$2; shift 2
fn() { awk -v n="$1" '
  !on && index($0, n "() {") == 1 { on = 1; print; if ($0 ~ /}$/) exit; next }
  on { print; if ($0 ~ /^}$/) exit }
' "$RUN"; }
for f in web last status new_key secret pub jitter sha size allowed layer seal_for wrap_seal wrap_to done_with take_back undo_command undo send receive; do
  body=$(fn "$f")
  [ -n "$body" ] || { echo "run.sh has no function $f"; exit 2; }
  eval "$body"
done
LAYER=$(awk '/^LAYER=\$\(cat <<.PYEOF.$/ { on = 1; next } on && /^PYEOF$/ { exit } on { print }' "$RUN")
[ -n "$LAYER" ] || { echo "run.sh has no LAYER"; exit 2; }
unset NOSTR_SECRET_KEY
PY=python3 KIND=29945 MAX=67108864 EXPIRY=3600
REAL=1 REAL_RELAY=$2 REAL_HOST=$3
umask 077
"$FN" "$@"
`
	cmd := exec.Command("bash", append([]string{"-c", script, "cross", runSh, fn}, args...)...)
	cmd.Env = append(os.Environ(), "NO_PROXY=127.0.0.1", "no_proxy=127.0.0.1")
	out, err := cmd.CombinedOutput()
	return string(out), err
}
