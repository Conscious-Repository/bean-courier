package main

import (
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"syscall"
	"time"

	"encoding/json"
)

// The forms of each part of a name. A part is checked before a path is
// built from it (scope 11.1).
var (
	hex64      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	digits     = regexp.MustCompile(`^[0-9]{1,12}$`)
	wrapName   = regexp.MustCompile(`^([0-9]{1,12})-([0-9a-f]{64})\.json$`)
	recordName = regexp.MustCompile(`^([0-9]{1,12})-([0-9a-f]{64})$`)
)

// Store is the state as plain files in one folder:
//
//	wraps/<p>/<expiration>-<id>.json
//	blobs/<hash>
//	uploads/<hash>/<hour of death>-<key>, an empty file
//	tmp/, for files that are not yet renamed
//
// One lock covers each change. The counts are in memory, and each sweep
// makes them again from the files.
type Store struct {
	dir  string
	lim  Limits
	now  func() time.Time
	log  *log.Logger
	lock *os.File // held while the program runs

	mu      sync.RWMutex
	wraps   int   // wrap files
	records int   // live uploads on record
	bytes   int64 // the size of all blob files
	held    int64 // the stated length of each upload in flight
}

type record struct {
	death int64
	key   string
}

type stored struct {
	path string
	at   int64
}

func openStore(dir string, lim Limits, now func() time.Time, lg *log.Logger) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("the state folder must be for its owner only: chmod 700 it")
	}
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		lock.Close()
		return nil, fmt.Errorf("another program holds the state folder")
	}
	for _, d := range []string{"tmp", "wraps", "blobs", "uploads"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return nil, err
		}
	}
	s := &Store{dir: dir, lim: lim, now: now, log: lg, lock: lock}
	s.Sweep(true)
	return s, nil
}

func (s *Store) path(parts ...string) string {
	return filepath.Join(append([]string{s.dir}, parts...)...)
}

// put writes a file as a temporary file, syncs it, and renames it.
func (s *Store) put(final string, data []byte) error {
	f, err := os.CreateTemp(s.path("tmp"), "w")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		if err = os.MkdirAll(filepath.Dir(final), 0o700); err == nil {
			if err = os.Rename(f.Name(), final); err == nil {
				syncDir(filepath.Dir(final))
			}
		}
	}
	return err
}

// readFile reads a wrap, and readDir a folder, with no change of the
// time of access. So a fetch leaves no time on the disk (section 11.1).
func readFile(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|noatime, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

func readDir(path string) []os.DirEntry {
	f, err := os.OpenFile(path, os.O_RDONLY|noatime, 0)
	if err != nil {
		return nil
	}
	defer f.Close()
	ents, _ := f.ReadDir(-1)
	return ents
}

func syncDir(dir string) {
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}

// AddWrap stores a wrap. A wrap that the host holds is taken before the
// cap is read (R10), so a full host never refuses a duplicate.
func (s *Store) AddWrap(p, id string, exp int64, raw []byte) (bool, string) {
	name := s.path("wraps", p, fmt.Sprintf("%d-%s.json", exp, id))
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Stat(name); err == nil {
		return true, "duplicate: the host holds this wrap"
	}
	if s.wraps >= s.lim.Wraps {
		s.log.Printf("cap: wraps, %d held", s.wraps)
		return false, "blocked: the host is full, try again later"
	}
	if err := s.put(name, raw); err != nil {
		return false, "error: the host could not store the wrap"
	}
	s.wraps++
	return true, ""
}

// Wraps names the files of the reader's wraps that have not expired, the
// newest first (R7, R8). p is the key of an AUTH, so it has the form of
// hex64. A wrap is renamed into place whole, so it is read with no lock,
// and the caller reads each file that it sends.
func (s *Store) Wraps(p string, since, until int64, limit int) []stored {
	now := s.now().Unix()
	ents := readDir(s.path("wraps", p))
	var got []stored
	for _, e := range ents {
		if dated(wrapName, e.Name()) <= now {
			continue
		}
		path := s.path("wraps", p, e.Name())
		raw, err := readFile(path)
		var t struct {
			At int64 `json:"created_at"`
		}
		if err != nil || json.Unmarshal(raw, &t) != nil || t.At < since || t.At > until {
			continue
		}
		got = append(got, stored{path, t.At})
	}
	sort.Slice(got, func(i, j int) bool {
		if got[i].at != got[j].at {
			return got[i].at > got[j].at
		}
		return got[i].path < got[j].path
	})
	return got[:min(limit, len(got))]
}

// Reserve holds room for an upload of n bytes (B9).
func (s *Store) Reserve(n int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bytes+s.held+n > s.lim.Store || s.records >= s.lim.Records {
		s.log.Printf("cap: store, %d bytes and %d uploads held", s.bytes, s.records)
		return false
	}
	s.held += n
	return true
}

func (s *Store) Release(n int64) {
	s.mu.Lock()
	s.held -= n
	s.mu.Unlock()
}

// Temp makes a file for an upload in flight.
func (s *Store) Temp() (*os.File, error) { return os.CreateTemp(s.path("tmp"), "u") }

// Commit renames a synced upload to its hash, and puts the key's upload on
// record. A key with a live upload of those bytes changes nothing (B7).
func (s *Store) Commit(tmp, hash, key string, n int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	blob := s.path("blobs", hash)
	_, had := os.Stat(blob)
	if had != nil {
		if err := os.Rename(tmp, blob); err != nil {
			return err
		}
		syncDir(filepath.Dir(blob))
		s.bytes += n
	}
	now := s.now().Unix()
	for _, r := range s.uploads(hash) {
		if r.key == key && r.death > now {
			return nil
		}
	}
	round := int64(s.lim.Round / time.Second)
	death := (now + int64(s.lim.Keep/time.Second) + round - 1) / round * round
	if err := s.put(s.path("uploads", hash, fmt.Sprintf("%d-%s", death, key)), nil); err != nil {
		if had != nil && os.Remove(blob) == nil {
			s.bytes -= n
		}
		return err
	}
	s.records++
	return nil
}

// dated reads the number that starts a name of the form, or -1.
func dated(re *regexp.Regexp, name string) int64 {
	if m := re.FindStringSubmatch(name); m != nil {
		n, _ := strconv.ParseInt(m[1], 10, 64)
		return n
	}
	return -1
}

// records reads the uploads of a hash on record. The lock is held.
func (s *Store) uploads(hash string) []record {
	ents := readDir(s.path("uploads", hash))
	var out []record
	for _, e := range ents {
		if d := dated(recordName, e.Name()); d >= 0 {
			out = append(out, record{d, e.Name()[len(e.Name())-64:]})
		}
	}
	return out
}

func (s *Store) live(hash string) bool {
	now := s.now().Unix()
	for _, r := range s.uploads(hash) {
		if r.death > now {
			return true
		}
	}
	return false
}

// Open gives a blob that has a live upload on record, or nil (B7).
func (s *Store) Open(hash string) (*os.File, int64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if !s.live(hash) {
		return nil, 0
	}
	f, err := os.OpenFile(s.path("blobs", hash), os.O_RDONLY|noatime, 0)
	if err != nil {
		return nil, 0
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, 0
	}
	return f, fi.Size()
}

// Delete removes the uploads of one key. The blob goes with the last live
// upload (B6). It says whether the key had an upload of the hash, and
// whether any key had one.
func (s *Store) Delete(hash, key string) (mine, any bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	recs, now := s.uploads(hash), s.now().Unix()
	for _, r := range recs {
		any = any || r.death > now
		if r.key == key {
			os.Remove(s.path("uploads", hash, fmt.Sprintf("%d-%s", r.death, r.key)))
			mine = mine || r.death > now
			if r.death > now {
				s.records--
			}
		}
	}
	if mine && !s.live(hash) {
		if fi, err := os.Stat(s.path("blobs", hash)); err == nil && os.Remove(s.path("blobs", hash)) == nil {
			s.bytes -= fi.Size()
		}
		os.RemoveAll(s.path("uploads", hash))
	}
	return mine, any
}

// Sweep removes what is dead, and each name of another form (R8, B8). It
// counts what stays. At the start it removes every temporary file.
func (s *Store) Sweep(start bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	ents, _ := os.ReadDir(s.path("tmp"))
	for _, e := range ents {
		fi, err := e.Info()
		if start || err != nil || now.Sub(fi.ModTime()) > s.lim.TempAge {
			os.RemoveAll(s.path("tmp", e.Name()))
		}
	}
	wraps, gone := s.prune("wraps", wrapName, now.Unix())
	s.wraps = 0
	for d, n := range wraps {
		s.wraps += n
		if n == 0 {
			os.Remove(s.path("wraps", d))
		}
	}
	kept, _ := s.prune("uploads", recordName, now.Unix())
	blobs, bytes, dropped := 0, int64(0), 0
	ents, _ = os.ReadDir(s.path("blobs"))
	for _, f := range ents {
		fi, err := f.Info()
		if err != nil || !f.Type().IsRegular() || !s.live(f.Name()) { // no live record, or a name of another form
			os.RemoveAll(s.path("blobs", f.Name()))
			dropped++
		} else {
			blobs++
			bytes += fi.Size()
		}
	}
	records := 0
	ents, _ = os.ReadDir(s.path("uploads"))
	for _, d := range ents {
		if _, err := os.Stat(s.path("blobs", d.Name())); err != nil {
			os.RemoveAll(s.path("uploads", d.Name())) // a record with no file
			continue
		}
		records += kept[d.Name()]
	}
	s.bytes, s.records = bytes, records
	s.log.Printf("sweep: removed %d wraps and %d blobs, holds %d wraps, %d blobs, %d bytes", gone, dropped, s.wraps, blobs, bytes)
}

// prune removes each folder under top whose name is not 64 hex digits. In
// the others it removes each file of another form or with a time that is
// past. It gives the count of files kept in each folder.
func (s *Store) prune(top string, form *regexp.Regexp, now int64) (map[string]int, int) {
	kept, gone := map[string]int{}, 0
	ents, _ := os.ReadDir(s.path(top))
	for _, d := range ents {
		if !d.IsDir() || !hex64.MatchString(d.Name()) {
			os.RemoveAll(s.path(top, d.Name()))
			continue
		}
		fs, _ := os.ReadDir(s.path(top, d.Name()))
		kept[d.Name()] = 0
		for _, f := range fs {
			if !f.Type().IsRegular() || dated(form, f.Name()) <= now {
				os.RemoveAll(s.path(top, d.Name(), f.Name()))
				gone++
			} else {
				kept[d.Name()]++
			}
		}
	}
	return kept, gone
}
