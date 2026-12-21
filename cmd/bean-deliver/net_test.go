package main

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestTransport holds N2 by reading the transport: no proxy, whatever
// the environment says. Go reads the variables once for each process,
// and never for a loopback name, so a test that plays a proxy could pass
// with the guard out (3.11).
func TestTransport(t *testing.T) {
	c := newClient(nil, standard)
	tr := c.Transport.(onlyTLS).rt.(*http.Transport)
	if tr.Proxy != nil {
		t.Fatal("the transport has a proxy")
	}
	if tr.TLSClientConfig.MinVersion != tls.VersionTLS12 || tr.MaxResponseHeaderBytes != maxHeader || !tr.DisableCompression {
		t.Fatalf("the transport: %+v", tr)
	}
}

// TestCertVariables holds N7: run clears SSL_CERT_FILE and SSL_CERT_DIR
// before any dial.
func TestCertVariables(t *testing.T) {
	t.Setenv("SSL_CERT_FILE", "/made-up/cert.pem")
	t.Setenv("SSL_CERT_DIR", "/made-up/certs")
	p := newPerson(t)
	p.must(nil, "help")
	if os.Getenv("SSL_CERT_FILE") != "" || os.Getenv("SSL_CERT_DIR") != "" {
		t.Fatal("a variable of certificates is set after run")
	}
}

// TestSocketRedirect holds N3 on the socket: a 307 at the upgrade is not
// followed, and the second stand-in sees no request.
func TestSocketRedirect(t *testing.T) {
	second := newStandIn(t)
	p, si, out := inbox(t, "")
	si.hook["UPGRADE"] = func(w http.ResponseWriter, r *http.Request) bool {
		http.Redirect(w, r, second.address(), http.StatusTemporaryRedirect)
		return true
	}
	p.roots.AddCert(second.s.Certificate())
	p.refused("receive: the relay answered 307 at the upgrade (it said: ", []string{testPass}, "receive", "-out", out)
	if len(second.log) != 0 {
		t.Fatalf("the redirect was followed: %v", second.log)
	}
}

// TestHeaderCap holds N4 on the headers of an answer: 16 KiB.
func TestHeaderCap(t *testing.T) {
	for _, c := range []struct {
		n  int
		ok bool
	}{{maxHeader - 1024, true}, {maxHeader + 1, false}} {
		s, _ := blobHost(t, true, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Made-Up", strings.Repeat("a", c.n))
			w.Write([]byte("x"))
		})
		roots := s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
		_, st, err := linkTo(s, roots).fetch(context.Background(), goodHash, 1)
		if (err == nil) != c.ok || (c.ok && st != 200) {
			t.Errorf("a header of %d bytes: status %d, %v", c.n, st, err)
		}
	}
}

// TestOldTLS: a host of TLS 1.1 is refused. Go's own floor for a client
// is 1.2 too, so this holds the client's line only together with Go's.
func TestOldTLS(t *testing.T) {
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("x")) }))
	s.TLS = &tls.Config{MaxVersion: tls.VersionTLS11}
	s.StartTLS()
	defer s.Close()
	roots := s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	if _, _, err := linkTo(s, roots).fetch(context.Background(), goodHash, 1); err == nil {
		t.Fatal("a host of TLS 1.1 is taken")
	}
}

// TestStalls holds N5 at the start of a request: a host that takes the
// connection and says nothing ends at the limit of TLS, and a host that
// sends no header ends at the limit of no progress.
func TestStalls(t *testing.T) {
	short := timeouts{dial: 300 * time.Millisecond, relay: time.Second, idle: 300 * time.Millisecond, blob: 10 * time.Second}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var held []net.Conn
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			held = append(held, c)
		}
	}()
	defer l.Close()
	lk := &link{c: newClient(nil, short), a: address{base: "https://" + l.Addr().String(), host: "127.0.0.1", secret: madeUpSecret}, t: short}
	start := time.Now()
	if _, st, err := lk.fetch(context.Background(), goodHash, 1); err == nil || st != noAnswer || !strings.Contains(err.Error(), "did not answer in time") {
		t.Errorf("a silent host: %d %v", st, err)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("the limit of TLS took %v", d)
	}

	var n atomic.Int32
	stop := make(chan struct{})
	s, _ := blobHost(t, true, func(w http.ResponseWriter, r *http.Request) { n.Add(1); <-stop })
	defer close(stop)
	roots := s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	lk = &link{c: newClient(roots, short), a: at(s), t: short}
	start = time.Now()
	if _, st, err := lk.fetch(context.Background(), goodHash, 1); err == nil || st != noAnswer {
		t.Errorf("a host with no header: %d %v", st, err)
	}
	if d := time.Since(start); d > 3*time.Second || n.Load() != 1 {
		t.Errorf("the limit of a header took %v, %d requests", d, n.Load())
	}
}

// TestRelayStalls holds N5 on the socket, where no limit of a blob
// stands behind the transport's own: a relay that takes the connection
// and says nothing ends at the limit of TLS, and one that sends no
// header to the upgrade ends at the limit of a header. The limit of the
// conversation is long here, so it is not the one that ends them.
func TestRelayStalls(t *testing.T) {
	short := timeouts{dial: 300 * time.Millisecond, relay: 20 * time.Second, idle: 300 * time.Millisecond, blob: 20 * time.Second}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			defer c.Close()
		}
	}()
	lk := &link{c: newClient(nil, short), a: address{base: "https://" + l.Addr().String(), host: "127.0.0.1", secret: madeUpSecret}, t: short}
	start := time.Now()
	if _, _, err := lk.fetchWraps(context.Background(), goodHash, goodHash, time.Now()); err == nil {
		t.Error("a silent relay: taken")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("the limit of TLS took %v", d)
	}

	stop := make(chan struct{})
	si := newStandIn(t)
	t.Cleanup(func() { close(stop) })
	si.hook["UPGRADE"] = func(w http.ResponseWriter, r *http.Request) bool { <-stop; return true }
	a, _ := parseAddress(si.address())
	lk = &link{c: newClient(si.roots(), short), a: a, t: short}
	start = time.Now()
	if _, _, err := lk.fetchWraps(context.Background(), goodHash, goodHash, time.Now()); err == nil {
		t.Error("a relay with no header: taken")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("the limit of a header took %v", d)
	}
}

// TestBlobInAll holds the limit of a fetch in all: a host that trickles
// a byte at a time, each within the limit of no progress.
func TestBlobInAll(t *testing.T) {
	short := timeouts{dial: time.Second, relay: time.Second, idle: 300 * time.Millisecond, blob: 600 * time.Millisecond}
	stop := make(chan struct{})
	s, _ := blobHost(t, true, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		for range 1000 {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
			}
			w.Write([]byte("x"))
			w.(http.Flusher).Flush()
		}
	})
	defer close(stop)
	roots := s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	lk := &link{c: newClient(roots, short), a: at(s), t: short}
	start := time.Now()
	if _, _, err := lk.fetch(context.Background(), goodHash, 1000); err == nil {
		t.Error("a trickle past the limit in all: taken")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("the limit in all took %v", d)
	}
	// A trickle of 20 bytes takes a second, past the limit of no
	// progress, and is read whole: each byte puts that limit off.
	slow := timeouts{dial: time.Second, relay: time.Second, idle: 300 * time.Millisecond, blob: 10 * time.Second}
	s2, _ := blobHost(t, true, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "20")
		w.WriteHeader(200)
		w.(http.Flusher).Flush()
		for range 20 {
			time.Sleep(50 * time.Millisecond)
			w.Write([]byte("x"))
			w.(http.Flusher).Flush()
		}
	})
	roots = s2.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	lk = &link{c: newClient(roots, slow), a: at(s2), t: slow}
	if b, _, err := lk.fetch(context.Background(), goodHash, 20); err != nil || len(b) != 20 {
		t.Errorf("a slow fetch with progress: %d bytes, %v", len(b), err)
	}
}

// TestAddressForm holds the one form of the address (3.9): the port, http
// and ws, and the segment.
func TestAddressForm(t *testing.T) {
	for _, good := range []string{
		"https://delivery.example.org/" + madeUpSecret,
		"wss://delivery.example.org:65535/" + madeUpSecret,
	} {
		if _, err := parseAddress(good); err != nil {
			t.Errorf("%s: refused: %v", good, err)
		}
	}
	for bad, want := range map[string]string{
		"https://delivery.example.org:65536/" + madeUpSecret:    "the port of the address is past 65535",
		"https://delivery.example.org:99999/" + madeUpSecret:    "the port of the address is past 65535",
		"http://delivery.example.org/" + madeUpSecret:           "this client takes only a wss:// line or an https:// line",
		"ws://delivery.example.org/" + madeUpSecret:             "this client takes only a wss:// line or an https:// line",
		"https://delivery.example.org/" + madeUpSecret[:25]:     "the address is not of the host's form",
		"https://Delivery.example.org/" + madeUpSecret:          "the address is not of the host's form",
		"https://delivery.example.org/" + madeUpSecret + "?x=1": "the address is not of the host's form",
	} {
		if _, err := parseAddress(bad); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	// N1 at host: http is refused, and nothing is written.
	p := newPerson(t)
	p.must([]string{testPass, testPass}, "init")
	p.refused("host: this client takes only a wss:// line or an https:// line of the operator. http:// and ws:// are refused", []string{"http://127.0.0.1:1/" + madeUpSecret}, "host")
	if _, err := os.Stat(p.dir + "/" + hostFile); err == nil {
		t.Fatal("the host file was written")
	}
}

// The private path keeps its original response rules.
func TestPrivateStoreStatus(t *testing.T) {
	s := newStandIn(t)
	s.hook["PUT"] = func(w http.ResponseWriter, r *http.Request) bool { w.WriteHeader(201); return true }
	s.hook["DELETE"] = func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("X-Reason", "unexpected reply")
		w.WriteHeader(204)
		return true
	}
	l := linkTo(s.s, s.roots())
	key, _ := testKey()
	b := []byte("private test")
	h := hashOf(b)
	if st, err := l.upload(context.Background(), b, h, key, time.Now(), ""); err == nil || st != 201 {
		t.Fatal("private PUT accepted a public status")
	}
	if st, why := l.remove(context.Background(), h, key, time.Now()); st != 204 || why != "unexpected reply" {
		t.Fatal("private DELETE accepted a public status")
	}
}
