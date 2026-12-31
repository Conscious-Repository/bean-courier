package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/nbd-wtf/go-nostr"
)

// Limits holds each limit and timeout, so that a test can use short ones.
type Limits struct {
	Keep     time.Duration // a blob, from its upload; a wrap, at most
	Round    time.Duration // the rounding of a time of death
	Skew     time.Duration // a clock that is ahead
	Blob     int64         // one blob
	Store    int64         // all blobs, with uploads in flight
	Wraps    int           // wraps held
	Records  int           // uploads on record
	Answer   int           // wraps in one answer
	Sockets  int           // sockets at once
	Uploads  int           // uploads at once
	Message  int64         // one message on a socket
	Headers  int           // the headers of a request
	Header   time.Duration // to read the headers
	Write    time.Duration // one write on a socket
	Idle     time.Duration // a socket with no message
	UpIdle   time.Duration // an upload with no progress
	UpTotal  time.Duration // an upload in all
	Sweep    time.Duration // between two sweeps
	TempAge  time.Duration // a temporary file that the sweep removes
	Shutdown time.Duration // for requests at a stop
}

// DefaultLimits are the numbers of scope 11.1.
func DefaultLimits() Limits {
	return Limits{
		Keep: 7 * 24 * time.Hour, Round: time.Hour, Skew: 5 * time.Minute,
		Blob: 64 << 20, Store: 4 << 30, Wraps: 10000, Records: 10000, Answer: 1000,
		Sockets: 64, Uploads: 4, Message: 16 << 10, Headers: 8 << 10,
		Header: 10 * time.Second, Write: 10 * time.Second, Idle: 2 * time.Minute,
		UpIdle: 30 * time.Second, UpTotal: 30 * time.Minute,
		Sweep: 10 * time.Minute, TempAge: time.Hour, Shutdown: 10 * time.Second,
	}
}

// A secret is 26 letters of base32 in lower case: 130 bits (G2).
var secretForm = regexp.MustCompile(`^[a-z2-7]{26}$`)

// Host serves the relay and blob store behind one private path or
// under the open policy for this instance.
type Host struct {
	lim      Limits
	now      func() time.Time
	secret   []byte
	open     *openPolicy
	relayURL string // the address of the relay, for AUTH (R5)
	blobURL  string // the address of the blob store, for descriptors
	name     string // the name of the host, for a server tag (B1)
	store    *Store
	log      *log.Logger
	ctx      context.Context
	stop     context.CancelFunc
	socks    chan struct{}
	ups      chan struct{}

	mu      sync.Mutex
	conns   map[*websocket.Conn]bool
	closing bool
}

// New checks the secret and the public address, and opens the store.
// public is ws:// or wss://, a name, an optional port, and no path.
func New(public, secret, state string, lim Limits, now func() time.Time, lg *log.Logger) (*Host, error) {
	return newHost(public, secret, state, lim, now, lg, nil)
}

func newHost(public, secret, state string, lim Limits, now func() time.Time, lg *log.Logger, policy *openPolicy) (*Host, error) {
	if policy == nil && !secretForm.MatchString(secret) {
		return nil, fmt.Errorf("the secret is not 26 letters a to z and digits 2 to 7")
	}
	u, err := url.Parse(public)
	if err != nil || (u.Scheme != "ws" && u.Scheme != "wss") || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.User != nil {
		return nil, fmt.Errorf("the public address is ws:// or wss://, a name, an optional port, and no path")
	}
	st, err := openStore(state, lim, now, lg, policy != nil)
	if err != nil {
		return nil, err
	}
	path := ""
	if policy == nil {
		path = "/" + secret
	}
	web := map[string]string{"ws": "http", "wss": "https"}[u.Scheme]
	ctx, stop := context.WithCancel(context.Background())
	return &Host{
		lim: lim, now: now, secret: []byte(secret), open: policy, store: st, log: lg, ctx: ctx, stop: stop,
		relayURL: u.Scheme + "://" + u.Host + path,
		blobURL:  web + "://" + u.Host + path,
		name:     strings.ToLower(u.Hostname()),
		socks:    make(chan struct{}, lim.Sockets),
		ups:      make(chan struct{}, lim.Uploads),
		conns:    map[*websocket.Conn]bool{},
	}, nil
}

// ServeHTTP is the gate (G1). The first segment of the path, as the
// request wrote it, is the secret. Every other request gets 403.
func (h *Host) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.open != nil {
		h.serveOpen(w, r)
		return
	}
	path, _, _ := strings.Cut(r.RequestURI, "?")
	first, rest, sub := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	gate := strings.HasPrefix(path, "/") && subtle.ConstantTimeCompare([]byte(first), h.secret) == 1
	if !gate || sub {
		// A body that never comes cannot hold the connection, also after
		// a refusal, when Go reads what is left of it. An upload moves it.
		http.NewResponseController(w).SetReadDeadline(time.Now().Add(h.lim.Header))
	}
	if !gate {
		refuse(w, http.StatusForbidden, "not this address, ask the operator for the current one")
		return
	}
	if !sub {
		h.serveRelay(w, r)
		return
	}
	h.serveBlob(w, r, rest)
}

func (h *Host) serveBlob(w http.ResponseWriter, r *http.Request, rest string) {
	switch {
	case rest == "upload" && r.Method == http.MethodPut:
		h.upload(w, r)
	case hex64.MatchString(rest) && (r.Method == http.MethodGet || r.Method == http.MethodHead):
		h.get(w, r, rest)
	case hex64.MatchString(rest) && r.Method == http.MethodDelete:
		h.delete(w, r, rest)
	default:
		refuse(w, http.StatusNotFound, "nothing is here")
	}
}

// Admit and track sockets at the gate shared by both modes. Refuse a
// busy socket with a deadline too, before reading any request body.
func (h *Host) serveRelay(w http.ResponseWriter, r *http.Request) {
	select {
	case h.socks <- struct{}{}:
		defer func() { <-h.socks }()
	default:
		http.NewResponseController(w).SetReadDeadline(time.Now())
		h.log.Printf("cap: sockets, %d open", h.lim.Sockets)
		refuse(w, http.StatusServiceUnavailable, "the host has too many connections, try again later")
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		// Not an upgrade: a body that never comes cannot hold the
		// connection. An upgrade keeps no deadline, since the socket
		// reads under its own context.
		http.NewResponseController(w).SetReadDeadline(time.Now())
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(h.lim.Message) // before the first read (R9)
	if !h.track(ws, true) {
		ws.Close(websocket.StatusServiceRestart, "the host restarts")
		return
	}
	defer h.track(ws, false)
	h.runRelay(ws)
}

// server is the HTTP server of the host, in the program and in the tests.
func server(h *Host, lim Limits) *http.Server {
	return &http.Server{
		Handler: h, ReadHeaderTimeout: lim.Header, MaxHeaderBytes: lim.Headers, IdleTimeout: lim.Idle,
		DisableGeneralOptionsHandler: true,                       // Go answers OPTIONS * itself (G1)
		ErrorLog:                     log.New(io.Discard, "", 0), // it prints addresses (L1)
	}
}

// refuse answers with one line of words, in X-Reason and in the body (B11).
func refuse(w http.ResponseWriter, code int, why string) {
	w.Header().Set("X-Reason", why)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	fmt.Fprintln(w, why)
}

// Run sweeps at each interval until Close.
func (h *Host) Run() {
	t := time.NewTicker(h.lim.Sweep)
	defer t.Stop()
	for {
		select {
		case <-h.ctx.Done():
			return
		case <-t.C:
			if err := h.store.Sweep(false); err != nil {
				h.log.Print("sweep interrupted, check storage")
			}
		}
	}
}

// Close closes each socket with the code for a restart (G2).
func (h *Host) Close() {
	h.stop()
	h.mu.Lock()
	h.closing = true
	var wg sync.WaitGroup
	for c := range h.conns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Close(websocket.StatusServiceRestart, "the host restarts")
		}()
	}
	h.mu.Unlock()
	wg.Wait()
}

// Unlock releases the lock on the state folder, after the HTTP server and
// the sweep loop have stopped.
func (h *Host) Unlock() { h.store.lock.Close() }

// track adds or removes a socket. It is false after Close.
func (h *Host) track(c *websocket.Conn, on bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if on && !h.closing {
		h.conns[c] = true
	} else {
		delete(h.conns, c)
	}
	return !h.closing
}

// maxStored is the largest event that fits in one message of a client, 64
// KiB with the frame of the answer around it.
const maxStored = 64<<10 - 512

// storable reports whether the bytes that the library wrote are the event
// that was signed, and fit in an answer. The library writes a byte that is
// not UTF-8 as six. One such wrap of 16 KB would stop each answer that
// holds it.
func storable(raw []byte) bool {
	var e nostr.Event
	return len(raw) <= maxStored && json.Unmarshal(raw, &e) == nil && e.CheckID()
}
