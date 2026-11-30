#!/usr/bin/env python3
"""guards.py: take each guard out once, and see its test fail.

    python3 tools/guards.py [name...]

Each entry names a guard, the edits that take it out, and the test that
must then fail. The script applies the edits, runs that test, and puts
the file back. It exits 1 if a test passes without its guard, if a
mutation does not build, or if an edit does not find its text.
"""
import platform
import subprocess
import sys

# (name, test, [(file, old, new), ...]). A test whose name ends in
# "Linux" runs on Linux only, and elsewhere its guard is skipped.
GUARDS = [
    ("G1 the compare of the secret", "TestG1Gate",
     [("host.go", "subtle.ConstantTimeCompare([]byte(first), h.secret) == 1", "subtle.ConstantTimeCompare([]byte(first), h.secret) >= 0")]),
    ("G1 the path as the request wrote it", "TestG1Gate",
     [("host.go", 'strings.Cut(r.RequestURI, "?")', 'r.URL.Path, "", false')]),
    ("G1 no answer of Go to OPTIONS *", "TestG1Gate",
     [("host.go", "DisableGeneralOptionsHandler: true,", "DisableGeneralOptionsHandler: false,")]),
    ("G2 the form of the secret", "TestG2SecretAndRestart",
     [("host.go", "if !secretForm.MatchString(secret) {", "if false {")]),
    ("G2 the code for a restart", "TestG2SecretAndRestart",
     [("host.go", 'c.Close(websocket.StatusServiceRestart, "the host restarts")', 'c.Close(websocket.StatusNormalClosure, "the host restarts")')]),
    ("R1 CheckID", "TestR1Event",
     [("relay.go", "	if !e.CheckID() {\n		return false, \"invalid: the id", "	if false {\n		return false, \"invalid: the id")]),
    ("R1 the form of the id and the key", "TestR1Event",
     [("relay.go", "if !hex64.MatchString(e.ID) || !hex64.MatchString(e.PubKey) {", "if len(e.ID) != 64 {")]),
    ("R1 the kind", "TestR1Event",
     [("relay.go", "if e.Kind != nostr.KindGiftWrap {", "if false {")]),
    ("R2 two members a tag", "TestR2Tags",
     [("relay.go", "case len(t) != 2:", "case len(t) < 2:")]),
    ("R2 one p", "TestR2Tags",
     [("relay.go", 'case t[0] == "p" && p == "" && hex64.MatchString(t[1]):', 'case t[0] == "p" && hex64.MatchString(t[1]):')]),
    ("R2 the form of p", "TestR2Tags",
     [("relay.go", 'case t[0] == "p" && p == "" && hex64.MatchString(t[1]):', 'case t[0] == "p" && p == "" && len(t[1]) == 64:')]),
    ("R2 one expiration in digits", "TestR2Tags",
     [("relay.go", 'case t[0] == "expiration" && exp == 0 && digits.MatchString(t[1]) && atoi(t[1]) > 0:', 'case t[0] == "expiration" && atoi(t[1]) > 0:')]),
    ("R3 the bound below", "TestR3Expiration",
     [("relay.go", "if exp <= now || exp > now+", "if exp < now || exp > now+")]),
    ("R3 the bound above", "TestR3Expiration",
     [("relay.go", "exp > now+int64((h.lim.Keep+h.lim.Round).Seconds())+skew", "exp > now+int64((h.lim.Keep+h.lim.Round).Seconds())+skew+1")]),
    ("R4 the bound ahead", "TestR4CreatedAt",
     [("relay.go", "if int64(e.CreatedAt) > now+skew {", "if false {")]),
    ("R5 CheckID", "TestR5Auth",
     [("relay.go", "ok := e.CheckID() && hex64", "ok := hex64")]),
    ("R5 one relay tag", "TestR5Auth",
     [("relay.go", 'count(e.Tags, "relay") == 1', 'count(e.Tags, "relay") >= 1')]),
    ("R5 one challenge tag", "TestR5Auth",
     [("relay.go", 'count(e.Tags, "challenge") == 1', 'count(e.Tags, "challenge") >= 1')]),
    ("R5 the check of the library", "TestR5Auth",
     [("relay.go", "_, ok = nip42.ValidateAuthEvent(e, c.challenge, c.h.relayURL)", "_, _ = nip42.ValidateAuthEvent(e, c.challenge, c.h.relayURL)")]),
    ("R5 the address of the settings", "TestR5Auth",
     [("relay.go", "nip42.ValidateAuthEvent(e, c.challenge, c.h.relayURL)", "nip42.ValidateAuthEvent(e, c.challenge, e.Tags[0][1])")]),
    ("R5 a challenge for each connection", "TestR5Auth",
     [("relay.go", "c := &conn{h: h, ws: ws, challenge: hex.EncodeToString(b)}", 'c := &conn{h: h, ws: ws, challenge: strings.Repeat("ab", 16) + hex.EncodeToString(b)[:0]}')]),
    ("R6 AUTH first", "TestR6Filter",
     [("relay.go", 'if c.who == "" {', "if false {")]),
    ("R6 one filter", "TestR6Filter",
     [("relay.go", "if len(fs) != 1 || json.Unmarshal(fs[0], &m) != nil {", "if len(fs) < 1 || json.Unmarshal(fs[0], &m) != nil {")]),
    ("R6 nothing outside the list", "TestR6Filter",
     [("relay.go", "		default:\n			return 0, 0, 0, false\n		}", "		default:\n		}")]),
    ("R6 one kind", "TestR6Filter",
     [("relay.go", "len(kinds) != 1 || kinds[0] != nostr.KindGiftWrap", "len(kinds) < 1 || kinds[0] != nostr.KindGiftWrap")]),
    ("R6 kind 1059", "TestR6Filter",
     [("relay.go", "len(kinds) != 1 || kinds[0] != nostr.KindGiftWrap", "len(kinds) != 1")]),
    ("R6 one key", "TestR6Filter",
     [("relay.go", "len(ps) != 1 || ps[0] != c.who", "len(ps) < 1 || ps[0] != c.who")]),
    ("R6 the key of the AUTH", "TestR6Filter",
     [("relay.go", "len(ps) != 1 || ps[0] != c.who", "len(ps) != 1")]),
    ("R6 an id is not empty", "TestR6Filter",
     [("relay.go", 'id == "" || utf8.RuneCountInString(id) > 64', "utf8.RuneCountInString(id) > 64")]),
    ("R6 an id of at most 64", "TestR6Filter",
     [("relay.go", 'id == "" || utf8.RuneCountInString(id) > 64', 'id == "" || utf8.RuneCountInString(id) > 65')]),
    ("R7 the newest first", "TestR7Answer",
     [("store.go", "return got[i].at > got[j].at", "return got[i].at < got[j].at")]),
    ("R7 the cap of an answer", "TestR7Answer",
     [("relay.go", "return since, until, min(limit, c.h.lim.Answer), true", "return since, until, limit, true")]),
    ("R8 the condition of the answer", "TestR8Expired",
     [("store.go", "		if dated(wrapName, e.Name()) <= now {\n			continue", "		if dated(wrapName, e.Name()) <= now-1000000 {\n			continue")]),
    ("R8 the sweep", "TestR8Expired",
     [("store.go", "if !f.Type().IsRegular() || dated(form, f.Name()) <= now {", "if !f.Type().IsRegular() || dated(form, f.Name()) < 0 {")]),
    ("R8 the empty folder", "TestR8Expired",
     [("store.go", '			os.Remove(s.path("wraps", d))', "			_ = d")]),
    ("R9 the read limit", "TestR9ReadLimit",
     [("relay.go", "	ws.SetReadLimit(h.lim.Message)", "")]),
    ("R10 a duplicate before the cap", "TestR10R11Caps",
     [("store.go", '	if _, err := os.Stat(name); err == nil {\n		return true, "duplicate: the host holds this wrap"\n	}\n', ""),
      ("store.go", '		return false, "blocked: the host is full, try again later"\n	}\n', '		return false, "blocked: the host is full, try again later"\n	}\n	if _, err := os.Stat(name); err == nil {\n		return true, "duplicate: the host holds this wrap"\n	}\n')]),
    ("R11 the cap of wraps", "TestR10R11Caps",
     [("store.go", "if s.wraps >= s.lim.Wraps {", "if false {")]),
    ("R11 the cap of sockets", "TestR10R11Caps",
     [("host.go", "socks:    make(chan struct{}, lim.Sockets),", "socks:    make(chan struct{}, 1000),")]),
    ("R12 as the library writes it", "TestR12AsWrittenAgain",
     [("relay.go", "func (h *Host) takeWrap(e *nostr.Event) (bool, string) {", "func (h *Host) takeWrap(e *nostr.Event, came ...[]byte) (bool, string) {"),
      ("relay.go", "raw, err := e.MarshalJSON()", "raw, err := came[0], error(nil)"),
      ("relay.go", "ok, why := c.h.takeWrap(&ev.Event)", "ok, why := c.h.takeWrap(&ev.Event, arr[1])")]),
    ("B1 one authorization", "TestB1Authorization",
     [("blob.go", 'if len(a) != 1 || !strings.HasPrefix(a[0], "Nostr ") {', "if len(a) != 1 {")]),
    ("B1 each alphabet of base64", "TestB1Authorization",
     [("blob.go", "base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding", "base64.RawURLEncoding")]),
    ("B1 the kind", "TestB1Authorization",
     [("blob.go", "case e.Kind != 24242 || !hex64.MatchString(e.PubKey):", "case !hex64.MatchString(e.PubKey):")]),
    ("B1 the form of the key", "TestB1Authorization",
     [("blob.go", "case e.Kind != 24242 || !hex64.MatchString(e.PubKey):", "case e.Kind != 24242:")]),
    ("B1 the verb", "TestB1Authorization",
     [("blob.go", "case len(ts) != 1 || ts[0] != verb:", "case len(ts) < 1:")]),
    ("B1 one t", "TestB1Authorization",
     [("blob.go", "case len(ts) != 1 || ts[0] != verb:", "case ts[0] != verb:")]),
    ("B1 one x", "TestB1Authorization",
     [("blob.go", "case len(xs) != 1 || !hex64.MatchString(xs[0]):", "case len(xs) < 1 || !hex64.MatchString(xs[0]):")]),
    ("B1 the form of x", "TestB1Authorization",
     [("blob.go", "case len(xs) != 1 || !hex64.MatchString(xs[0]):", "case len(xs) != 1:")]),
    ("B1 the expiration", "TestB1Authorization",
     [("blob.go", "case atoi(exps[0]) <= now:", "case atoi(exps[0]) < now:")]),
    ("B1 an expiration is needed", "TestB1Authorization",
     [("blob.go", "case len(exps) != 1 || !digits.MatchString(exps[0]):", "case len(exps) > 1 || (len(exps) == 1 && !digits.MatchString(exps[0])):")]),
    ("B1 a time ahead", "TestB1Authorization",
     [("blob.go", "case int64(e.CreatedAt) > now+int64(h.lim.Skew.Seconds()):", "case false:")]),
    ("B1 the server tag", "TestB1Authorization",
     [("blob.go", "case len(servers) > 0 && !contains(servers, h.name):", "case false:")]),
    ("B1 CheckID", "TestB1Authorization",
     [("blob.go", "	case !e.CheckID():\n", "	case false:\n")]),
    ("B1 the signature", "TestB1Authorization",
     [("blob.go", "if ok, _ := e.CheckSignature(); !ok {", "if false {")]),
    ("B1 a stated length", "TestB1Authorization",
     [("blob.go", "	if n < 0 {\n", "	if false {\n")]),
    ("B2 the compare of the hash", "TestB2B3Hash",
     [("blob.go", "case hex.EncodeToString(sum.Sum(nil)) != x:", "case hex.EncodeToString(sum.Sum(nil)) != x && false:")]),
    ("B4 the cap of a blob", "TestB4Size",
     [("blob.go", "if n > h.lim.Blob {", "if false {")]),
    ("B5 no-store", "TestB5Get",
     [("blob.go", 'hd.Set("Cache-Control", "no-store")', "")]),
    ("B5 nosniff", "TestB5Get",
     [("blob.go", 'hd.Set("X-Content-Type-Options", "nosniff")', "")]),
    ("B5 no Date", "TestB5Get",
     [("blob.go", 'hd["Date"] = nil', "")]),
    ("B5 the form of the name", "TestB5Get",
     [("host.go", "case hex64.MatchString(rest) && (r.Method == http.MethodGet", 'case len(rest) >= 64 && !strings.Contains(rest, "/") && (r.Method == http.MethodGet'),
      ("store.go", 'f, err := os.OpenFile(s.path("blobs", hash), os.O_RDONLY|noatime, 0)', 'f, err := os.OpenFile(s.path("blobs", strings.ToLower(hash[:64])), os.O_RDONLY|noatime, 0)'),
      ("store.go", "	if !s.live(hash) {\n		return nil, 0", "	if !s.live(strings.ToLower(hash[:64])) {\n		return nil, 0"),
      ("store.go", '	"sort"\n', '	"sort"\n	"strings"\n')]),
    ("B6 the compare of the key", "TestB6Delete",
     [("store.go", "		if r.key == key {\n			os.Remove", "		if true {\n			os.Remove")]),
    ("B6 the last live upload", "TestB6Delete",
     [("store.go", "if mine && !s.live(hash) {", "if mine {")]),
    ("B7 the condition of GET", "TestB7Death",
     [("store.go", "	if !s.live(hash) {\n		return nil, 0", "	if false {\n		return nil, 0")]),
    ("B7 the sweep", "TestB7Death",
     [("store.go", "if !f.Type().IsRegular() || dated(form, f.Name()) <= now {", "if !f.Type().IsRegular() || dated(form, f.Name()) < 0 {")]),
    ("B7 the check for the key", "TestB7Death",
     [("store.go", "		if r.key == key && r.death > now {\n			return nil", "		if r.key == key && r.death > now && false {\n			return nil")]),
    ("B7 the rounding to the hour", "TestB7Death",
     [("store.go", "+ round - 1) / round * round", ") / 1 * 1 + 0*round")]),
    ("B8 an old temporary file", "TestB8Sweep",
     [("store.go", "now.Sub(fi.ModTime()) > s.lim.TempAge", "fi == nil")]),
    ("B8 a new temporary file stays", "TestB8Sweep",
     [("store.go", "now.Sub(fi.ModTime()) > s.lim.TempAge", "fi != nil")]),
    ("B8 a folder of another form", "TestB8Sweep",
     [("store.go", "		if !d.IsDir() || !hex64.MatchString(d.Name()) {\n			os.RemoveAll(s.path(top, d.Name()))", "		if !d.IsDir() {\n			os.RemoveAll(s.path(top, d.Name()))")]),
    ("B8 a file of another form", "TestB8Sweep",
     [("store.go", "if !f.Type().IsRegular() || dated(form, f.Name()) <= now {", "if !f.Type().IsRegular() || (dated(form, f.Name()) >= 0 && dated(form, f.Name()) <= now) {")]),
    ("B8 a record with no file", "TestB8Sweep",
     [("store.go", '			os.RemoveAll(s.path("uploads", d.Name())) // a record with no file', "")]),
    ("B8 a file with no record", "TestB8Sweep",
     [("store.go", "|| !s.live(f.Name()) { // no live record", "|| false { // no live record")]),
    ("B9 the reservation", "TestB9Reservation",
     [("store.go", "if s.bytes+s.held+n > s.lim.Store ||", "if s.bytes+n > s.lim.Store ||")]),
    ("B9 the cap of the store", "TestB9Reservation",
     [("store.go", "if s.bytes+s.held+n > s.lim.Store ||", "if false ||")]),
    ("B10 uploads at once", "TestB10Uploads",
     [("host.go", "ups:      make(chan struct{}, lim.Uploads),", "ups:      make(chan struct{}, 1000),")]),
    ("B10 no progress", "TestB10Uploads",
     [("blob.go", "if d := time.Now().Add(idle); d.Before(end) {", "if d := time.Now().Add(time.Hour); d.Before(end) {")]),
    ("B10 the time in all", "TestB10Uploads",
     [("blob.go", "if d := time.Now().Add(idle); d.Before(end) {", "if d := time.Now().Add(idle); true {")]),
    ("B10 a body that never comes", "TestB10Uploads",
     [("host.go", "http.NewResponseController(w).SetReadDeadline(time.Now().Add(h.lim.Header))", "http.NewResponseController(w).SetReadDeadline(time.Time{})")]),
    ("R2 an expiration of zero", "TestR2Tags",
     [("relay.go", "digits.MatchString(t[1]) && atoi(t[1]) > 0:", "digits.MatchString(t[1]):")]),
    ("R13 a NOTICE for a COUNT with no id", "TestR13OtherMessages",
     [("relay.go", '		} else {\n			c.send("NOTICE", "this relay does not count")\n		}', "		}")]),
    ("G1 no deadline on a failed upgrade", "TestG1RelayBody",
     [("relay.go", "		http.NewResponseController(w).SetReadDeadline(time.Now())\n", "		_ = time.Now\n")]),
    ("G2 the mode of the secret file", "TestG2SecretFile",
     [("main.go", "if fi.Mode().Perm()&mask != 0 {", "if fi.Mode().Perm()&mask != 0 && false {")]),
    ("the mode of the state folder", "TestStateFolder",
     [("store.go", "if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm()&0o077 != 0 {", "if _, err := os.Stat(dir); err != nil {")]),
    ("one program on a state folder", "TestStateFolder",
     [("store.go", "if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {", "if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil && false {")]),
    ("B5 a fetch that takes no bytes", "TestB5SlowFetch",
     [("blob.go", "io.Copy(&pacedW{w: w, rc: http.NewResponseController(w), idle: h.lim.UpIdle, end: time.Now().Add(h.lim.UpTotal)}, f)", "io.Copy(w, f)")]),
    ("B6 404 when no key has an upload", "TestB6Delete",
     [("blob.go", "	case !any:\n", "	case !any && false:\n")]),
    ("B9 the cap of uploads on record", "TestB9Records",
     [("store.go", "if s.bytes+s.held+n > s.lim.Store || s.records >= s.lim.Records {", "if s.bytes+s.held+n > s.lim.Store {")]),
    ("B9 the count of the sweep", "TestB9Records",
     [("store.go", "		records += kept[d.Name()]\n", "		records += 0 * kept[d.Name()]\n")]),
    ("B9 the count of a delete", "TestB9Records",
     [("store.go", "			if r.death > now {\n				s.records--\n			}", "			_ = now")]),
    ("B5 no time of access", "TestNoAtimeLinux",
     [("noatime_linux.go", "const noatime = syscall.O_NOATIME", "const noatime = syscall.O_NOATIME * 0")]),
    ("G2 a group only in the folder of credentials", "TestG2SecretFile",
     [("main.go", "		mask = 0o007\n", "		mask = 0o007\n	}\n	{\n		mask = 0o007\n")]),
    ("B5 no time of access of a folder", "TestNoAtimeLinux",
     [("store.go", "func readDir(path string) []os.DirEntry {\n	f, err := os.OpenFile(path, os.O_RDONLY|noatime, 0)", "func readDir(path string) []os.DirEntry {\n	f, err := os.OpenFile(path, os.O_RDONLY, 0)")]),
    ("B11 no colon", "TestB6Delete",
     [("blob.go", '"only a key that uploaded this blob can delete it"', '"forbidden: only a key that uploaded this blob can delete it"')]),
    ("B11 the words in X-Reason", "TestB2B3Hash",
     [("host.go", '	w.Header().Set("X-Reason", why)\n', "")]),
]


def run(test):
    p = subprocess.run(["go", "test", "-count=1", "-timeout", "60s", "-run", "^" + test + "$", "."], capture_output=True, text=True)
    out = p.stdout + p.stderr
    if "[build failed]" in out or "[setup failed]" in out:
        return "BROKEN"
    if p.returncode == 0:
        return "PASSES"
    # A test that hangs without its guard holds it too, and says so.
    return "hangs" if "panic: test timed out" in out else "fails"


def main(argv):
    want = set(argv[1:])
    bad = 0
    for name, test, edits in GUARDS:
        if want and not any(w in name for w in want):
            continue
        if test.endswith("Linux") and platform.system() != "Linux":
            print("%-8s %-44s %s" % ("skipped", name, test))
            continue
        saved = {}
        ok = True
        for f, old, new in edits:
            src = saved.get(f) or open(f).read()
            saved.setdefault(f, src)
            cur = open(f).read()
            if cur.count(old) != 1:
                ok = False
                break
            open(f, "w").write(cur.replace(old, new))
        try:
            result = run(test) if ok else "MISSING"
        finally:
            for f, src in saved.items():
                open(f, "w").write(src)
        if result not in ("fails", "hangs"):
            bad += 1
        print("%-8s %-44s %s" % (result, name, test))
    print("guards: %d not held" % bad)
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
