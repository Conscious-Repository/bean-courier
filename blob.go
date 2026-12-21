package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nbd-wtf/go-nostr"
)

// authorize reads an authorization of kind 24242 for one verb (B1). It
// gives the key that signed and the hash of the x tag, or the words of a
// refusal. Any key may sign.
func (h *Host) authorize(r *http.Request, verb string) (key, x, why string) {
	a := r.Header.Values("Authorization")
	if len(a) != 1 || !strings.HasPrefix(a[0], "Nostr ") {
		return "", "", "send one authorization of kind 24242"
	}
	var e nostr.Event
	raw := decode64(strings.TrimPrefix(a[0], "Nostr "))
	if raw == nil || e.UnmarshalJSON(raw) != nil {
		return "", "", "the authorization could not be read"
	}
	now := h.now().Unix()
	var ts, xs, exps, servers []string
	for _, t := range e.Tags {
		if h.open != nil && len(t) > 0 && t[0] == "server" && len(t) != 2 {
			return "", "", "the server tag is malformed"
		}
		if len(t) < 2 {
			continue
		}
		switch t[0] {
		case "t":
			ts = append(ts, t[1])
		case "x":
			xs = append(xs, t[1])
		case "expiration":
			exps = append(exps, t[1])
		case "server":
			servers = append(servers, strings.ToLower(t[1]))
		}
	}
	switch {
	case e.Kind != 24242 || !hex64.MatchString(e.PubKey):
		return "", "", "the authorization is not of kind 24242"
	case len(ts) != 1 || ts[0] != verb:
		return "", "", "the authorization is not for " + verb
	case len(xs) != 1 || !hex64.MatchString(xs[0]):
		return "", "", "the authorization needs one x tag of 64 hex digits in lower case"
	case len(exps) != 1 || !digits.MatchString(exps[0]):
		return "", "", "the authorization needs one expiration in digits"
	case atoi(exps[0]) <= now:
		return "", "", "the authorization has expired, check the clock of your machine"
	case int64(e.CreatedAt) > now+int64(h.lim.Skew.Seconds()):
		return "", "", "the time of the authorization is ahead of the clock of the host, check the clock of your machine"
	case h.open != nil && len(servers) != 1:
		return "", "", "name this host in one server tag"
	case len(servers) > 0 && !contains(servers, h.name):
		return "", "", "the authorization names another host"
	case !e.CheckID():
		return "", "", "the id of the authorization is not its hash"
	}
	if ok, _ := e.CheckSignature(); !ok {
		return "", "", "the signature of the authorization does not hold"
	}
	return e.PubKey, xs[0], ""
}

// decode64 takes base64 of either alphabet, padded or not.
func decode64(s string) []byte {
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b
		}
	}
	return nil
}

func atoi(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// upload takes PUT /upload (B1, B2, B4, B9, B10, B12). X-SHA-256 is not
// read (B3): the bytes are hashed and held to the x tag.
func (h *Host) upload(w http.ResponseWriter, r *http.Request) {
	key, x, why := h.authorize(r, "upload")
	if why != "" {
		refuse(w, http.StatusUnauthorized, why)
		return
	}
	n := r.ContentLength
	if n < 0 {
		refuse(w, http.StatusLengthRequired, "state the length of the upload")
		return
	}
	if n > h.lim.Blob {
		refuse(w, http.StatusRequestEntityTooLarge, "a blob is too large for this host")
		return
	}
	select {
	case h.ups <- struct{}{}:
		defer func() { <-h.ups }()
	default:
		h.log.Printf("cap: uploads, %d at once", h.lim.Uploads)
		refuse(w, http.StatusServiceUnavailable, "too many uploads at once, try again later")
		return
	}
	if !h.store.Reserve(n) {
		refuse(w, http.StatusInsufficientStorage, "the host is full, try again later")
		return
	}
	defer h.store.Release(n)
	f, err := h.store.Temp()
	if err != nil {
		refuse(w, http.StatusInternalServerError, "the host could not store the blob")
		return
	}
	defer os.Remove(f.Name())
	defer f.Close()
	rc := http.NewResponseController(w)
	body := &paced{r: r.Body, rc: rc, idle: h.lim.UpIdle, end: time.Now().Add(h.lim.UpTotal)}
	sum := sha256.New()
	// Go's server ends a body at its stated length, and an early end is an
	// error. So the bytes that are hashed are n bytes.
	_, err = io.Copy(io.MultiWriter(f, sum), body)
	switch {
	case err != nil:
		refuse(w, http.StatusRequestTimeout, "the upload was too slow or was cut")
	case hex.EncodeToString(sum.Sum(nil)) != x:
		refuse(w, http.StatusConflict, "the bytes do not have the hash of the x tag")
	case f.Sync() != nil || f.Close() != nil || h.store.Commit(f.Name(), x, key, n) != nil:
		refuse(w, http.StatusInternalServerError, "the host could not store the blob")
	default:
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"url": h.blobURL + "/" + x, "sha256": x, "size": n,
			"type": "application/octet-stream", "uploaded": h.now().Unix(),
		})
	}
}

// paced ends an upload with no progress for idle, and at end in all (B10).
type paced struct {
	r    io.Reader
	rc   *http.ResponseController
	idle time.Duration
	end  time.Time
}

func (p *paced) Read(b []byte) (int, error) {
	p.rc.SetReadDeadline(deadline(p.idle, p.end))
	return p.r.Read(b)
}

// pacedW ends a fetch that takes no bytes for idle, and at end in all.
type pacedW struct {
	w    io.Writer
	rc   *http.ResponseController
	idle time.Duration
	end  time.Time
}

func (p *pacedW) Write(b []byte) (int, error) {
	p.rc.SetWriteDeadline(deadline(p.idle, p.end))
	return p.w.Write(b)
}

func deadline(idle time.Duration, end time.Time) time.Time {
	if d := time.Now().Add(idle); d.Before(end) {
		return d
	}
	return end
}

// get serves GET and HEAD /<hash> with no authorization (B5, B7).
func (h *Host) get(w http.ResponseWriter, r *http.Request, hash string) {
	f, err := h.store.Open(hash)
	if err != nil {
		refuse(w, 500, "the store could not check this blob")
		return
	}
	if f == nil {
		refuse(w, http.StatusNotFound, "the host has no blob under this hash")
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		refuse(w, 500, "the store could not check this blob")
		return
	}
	size := fi.Size()
	hd := w.Header()
	hd["Date"] = nil
	hd.Set("Content-Type", "application/octet-stream")
	hd.Set("Content-Length", strconv.FormatInt(size, 10))
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		io.Copy(&pacedW{w: w, rc: http.NewResponseController(w), idle: h.lim.UpIdle, end: time.Now().Add(h.lim.UpTotal)}, f)
	}
}

// delete takes DELETE /<hash> from a key that uploaded it (B6).
func (h *Host) delete(w http.ResponseWriter, r *http.Request, hash string) {
	key, x, why := h.authorize(r, "delete")
	if why == "" && x != hash {
		why = "the authorization names another hash"
	}
	if why != "" {
		refuse(w, http.StatusUnauthorized, why)
		return
	}
	switch mine, any, err := h.store.Delete(hash, key); {
	case err != nil:
		refuse(w, 500, "the store could not confirm deletion")
		return
	case !any:
		refuse(w, http.StatusNotFound, "the host has no blob under this hash")
		return
	case !mine:
		refuse(w, http.StatusForbidden, "only a key that uploaded this blob can delete it")
		return
	}
	w.WriteHeader(http.StatusOK)
}
