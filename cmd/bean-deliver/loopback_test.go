package main

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base32"
	"encoding/hex"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// TestLoopback runs the whole path against this repository's host on
// loopback (3.11). It builds the root with go build -C, starts it with a
// made-up secret and a scratch state folder, and puts a small end of TLS
// before it, with a certificate that the test makes. Two made-up people
// run init to receive through the client's own functions, one package
// each way. A third, whom the reader has not pinned, sends one that is
// not fetched. The keys are made up, and each package is random bytes
// after an age header.
func TestLoopback(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the host")
	}
	tmp := t.TempDir()
	bin := filepath.Join(tmp, "bean-courier")
	build := exec.Command("go", "build", "-C", "../..", "-o", bin, ".")
	if out, err := build.CombinedOutput(); err != nil {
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
	if err := os.WriteFile(secretFile, []byte(secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	hostLog := &safeBuf{}
	host := exec.Command(bin, "-listen", hostAddr, "-public", "wss://"+tlsAddr,
		"-secret-file", secretFile, "-state", filepath.Join(tmp, "state"))
	host.Stdout, host.Stderr = hostLog, hostLog
	if err := host.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { host.Process.Signal(syscall.SIGTERM); host.Wait() })
	waitFor403(t, "http://"+hostAddr+"/", hostLog)

	alice, bob := newPerson(t), newPerson(t)
	alice.roots, bob.roots = roots, roots
	alice.secrets, bob.secrets = []string{secret}, []string{secret}
	aliceWords := "able baker charlie delta echo foxtrot golf hotel"
	bobWords := "india juliet kilo lima mike november oscar papa"

	// Once, each: a key, the host, a contact file, a pin.
	alice.must([]string{testPass, testPass}, "init")
	bob.must([]string{testPass, testPass}, "init")
	alice.must([]string{"wss://" + tlsAddr + "/" + secret, testPass}, "host")
	bob.must([]string{"https://" + tlsAddr + "/" + secret, testPass}, "host")
	aliceFile, bobFile := filepath.Join(tmp, "alice.contact"), filepath.Join(tmp, "bob.contact")
	alice.must(nil, "me", "-address", madeAddr(t), "-out", aliceFile)
	bob.must(nil, "me", "-address", madeAddr(t), "-out", bobFile)
	alice.must([]string{bobWords, testPass}, "contact", "add", "bob", bobFile)
	bob.must([]string{aliceWords, testPass}, "contact", "add", "alice", aliceFile)

	// One package each way.
	deliver(t, alice, bob, "bob", aliceWords, 5000, false)
	deliver(t, bob, alice, "alice", bobWords, 70000, true)

	// A third person, whom bob has not pinned, sends to bob (R19).
	carol := newPerson(t)
	carol.roots = roots
	carol.secrets = []string{secret}
	carol.must([]string{testPass, testPass}, "init")
	carol.must([]string{"https://" + tlsAddr + "/" + secret, testPass}, "host")
	carol.must([]string{bobWords, testPass}, "contact", "add", "bob", bobFile)
	stray := filepath.Join(carol.dir, "package")
	os.WriteFile(stray, sealedLike(3000), 0o600)
	carol.must([]string{testPass}, "send", "bob", stray, "sha256:"+strings.Repeat("ab", 32))

	// A second run finds alice's wrap on seen-wraps, and refuses carol's:
	// it fetches nothing, and exits 1, since one notice was refused.
	before := bob.out.Len()
	in := filepath.Join(bob.dir, "in")
	bob.refused("receive: 1 of 2 notices were refused or not fetched", []string{testPass}, "receive", "-out", in)
	if got := bob.out.String()[before:]; !strings.Contains(got, "Packages received: 0. Seen before, and skipped: 1. In the folder already: 0.") ||
		!strings.Contains(got, "  1 from a key that is not pinned, and the next run looks again\n") {
		t.Fatalf("a second receive:\n%s", got)
	}
	if ls, _ := os.ReadDir(in); len(ls) != 1 {
		t.Fatalf("bob's folder holds %d files, want alice's alone", len(ls))
	}

	// carol takes her package back: the host answers 404, and her line
	// in uploads goes (T3, T4, T5).
	carol.must([]string{testPass}, "take-back", hashOf(sealedFile(t, stray)))
	if !strings.Contains(carol.out.String(), "taken back: the host answers 404 for "+hashOf(sealedFile(t, stray))) {
		t.Fatalf("take-back:\n%s", carol.out.String())
	}
	if b, _ := os.ReadFile(filepath.Join(carol.dir, uploadsFile)); len(b) != 0 {
		t.Fatalf("uploads after take-back: %q", b)
	}
	// list asks nothing, and shows no secret.
	bob.must(nil, "list")

	// Each line at the left margin starts with a fixed word, as help and
	// the README say. A line with two spaces first belongs to the one
	// above it.
	for _, p := range []*person{alice, bob, carol} {
		for _, l := range strings.Split(strings.TrimSuffix(p.out.String(), "\n"), "\n") {
			if strings.HasPrefix(l, "  ") {
				continue
			}
			word, _, _ := strings.Cut(l, ":")
			if !strings.Contains(" made host wrote contact pinned to send sent receive received taken back list take-back send ", " "+word+" ") {
				t.Errorf("a line at the margin starts with no fixed word: %q", l)
			}
		}
	}

	// No line of output, no prompt and no line of the host's log holds
	// the secret (S18, R31).
	for who, s := range map[string]string{
		"alice": alice.out.String() + strings.Join(alice.asked, "\n"),
		"bob":   bob.out.String() + strings.Join(bob.asked, "\n"),
		"carol": carol.out.String() + strings.Join(carol.asked, "\n"),
		"host":  hostLog.String(),
	} {
		if strings.Contains(s, secret) {
			t.Errorf("the output of %s holds the secret:\n%s", who, s)
		}
	}
	t.Logf("alice:\n%s", alice.out.String())
	t.Logf("bob:\n%s", bob.out.String())
}

// deliver sends one package of n bytes from one person to the other, and
// checks the file that the reader's receive writes. The package has the
// form of one sealed to an address, and random bytes after its stanza.
// With dot, the reader goes into the out folder and names it as a dot.
func deliver(t *testing.T, from, to *person, toName, fromWords string, n int, dot bool) {
	t.Helper()
	pkg := sealedLike(n)
	file := filepath.Join(from.dir, "package")
	if err := os.WriteFile(file, pkg, 0o600); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(pkg)
	hash := hex.EncodeToString(sum[:])
	share := make([]byte, 32)
	rand.Read(share)
	shareID := "sha256:" + hex.EncodeToString(share)

	from.must([]string{testPass}, "send", toName, file, shareID)
	if !strings.Contains(from.out.String(), "sent: "+fmt.Sprint(n)+" bytes") {
		t.Fatalf("send says no sent line:\n%s", from.out.String())
	}
	// uploads holds one line for the one send, with the upload's key.
	ups, _ := os.ReadFile(filepath.Join(from.dir, uploadsFile))
	if ls := strings.Split(strings.TrimSuffix(string(ups), "\n"), "\n"); len(ls) != 1 || !strings.HasPrefix(ls[0], hash+" "+shareID+" "+toName+" ") {
		t.Fatalf("uploads: %q", ups)
	}

	in := filepath.Join(to.dir, "in")
	os.MkdirAll(in, 0o700)
	before := to.out.Len()
	if dot {
		t.Chdir(in)
		to.must([]string{testPass}, "receive", "-out", ".")
	} else {
		to.must([]string{testPass}, "receive", "-out", in)
	}
	said := to.out.String()[before:]
	// The path in the printed command is safe to copy (R1).
	var path string
	for _, l := range strings.Split(said, "\n") {
		if strings.Contains(l, "bean check-bundle") {
			path = l[strings.LastIndex(l[:len(l)-1], `"`)+1 : len(l)-1]
		}
	}
	if !outForm.MatchString(path) || !strings.HasSuffix(path, hash+".bean") || (dot && path != hash+".bean") {
		t.Fatalf("the path in the printed command: %q", path)
	}
	got, err := os.ReadFile(filepath.Join(in, hash+".bean"))
	if err != nil {
		t.Fatalf("no file %s.bean:\n%s", hash, said)
	}
	gs := sha256.Sum256(got)
	if hex.EncodeToString(gs[:]) != hash {
		t.Fatal("the file that receive wrote has another SHA-256")
	}
	if !strings.Contains(said, `-signer "`+fromWords+`"`) || !strings.Contains(said, "Packages received: 1.") {
		t.Fatalf("receive did not print the check with the words that were typed:\n%s", said)
	}
	if strings.Contains(said, shareID) {
		t.Fatalf("receive printed the whole share id:\n%s", said)
	}
	seen, _ := os.ReadFile(filepath.Join(to.dir, seenShares))
	if !strings.Contains(string(seen), shareID+" "+hash) {
		t.Fatalf("seen-shares holds no line for the share: %q", seen)
	}
}

func sealedFile(t *testing.T, f string) []byte {
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// testCert makes a certificate for 127.0.0.1, and gives it as a root.
func testCert(t *testing.T) (*x509.CertPool, *tls.Config) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "made-up end of TLS"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	return roots, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
}

// endOfTLS ends TLS, and passes the bytes on to the host, as a tunnel
// does.
func endOfTLS(l net.Listener, to string) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			h, err := net.Dial("tcp", to)
			if err != nil {
				return
			}
			defer h.Close()
			var once sync.Once
			done := make(chan struct{})
			pipe := func(dst, src net.Conn) {
				io.Copy(dst, src)
				once.Do(func() { close(done) })
			}
			go pipe(h, c)
			go pipe(c, h)
			<-done
		}()
	}
}

func freePort(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// madeUpSecretOf makes a secret of the host's form.
func madeUpSecretOf(t *testing.T) string {
	b := make([]byte, 20)
	rand.Read(b)
	return strings.ToLower(base32.StdEncoding.EncodeToString(b))[:26]
}

// waitFor403 waits until the host answers its gate. The test's own plain
// client reaches it, not the client's transport.
func waitFor403(t *testing.T, url string, log *safeBuf) {
	waitForStatus(t, url, log, http.StatusForbidden)
}
func waitForStatus(t *testing.T, url string, log *safeBuf, code int) {
	for range 100 {
		if resp, err := http.Get(url); err == nil {
			resp.Body.Close()
			if resp.StatusCode == code {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("the host did not start:\n%s", log.String())
}

// safeBuf is the host's log, which the test reads while the host writes.
type safeBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *safeBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *safeBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }
