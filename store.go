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
	"time"

	"encoding/json"
)

// The forms of each part of a name. A part is checked before a path is
// built from it (scope 11.1).
var (
	hex64      = regexp.MustCompile(`^[0-9a-f]{64}$`)
	hex128     = regexp.MustCompile(`^[0-9a-f]{128}$`)
	digits     = regexp.MustCompile(`^[1-9][0-9]{0,11}$`)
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
	each int      // the most wraps of one key, or 0 for no such cap

	mu      sync.RWMutex
	wraps   int   // wrap files
	records int   // live uploads on record
	bytes   int64 // the size of all blob files
	held    int64 // the stated length of each upload in flight
}

type stored struct {
	path string
	at   int64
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

func readDir(path string) ([]os.DirEntry, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|noatime, 0)
	if os.IsNotExist(err) {
		_, err = os.Stat(filepath.Dir(path))
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(-1)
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
	if s.wraps >= s.lim.Wraps || s.full(p) {
		s.log.Printf("cap: wraps, %d held", s.wraps)
		return false, "blocked: the host or that mailbox is full, try again later"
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
func (s *Store) Wraps(p string, since, until int64, limit int) ([]stored, error) {
	now := s.now().Unix()
	ents, err := readDir(s.path("wraps", p))
	if err != nil {
		return nil, err
	}
	var got []stored
	for _, e := range ents {
		if dated(wrapName, e.Name()) <= now || limit == 0 {
			continue
		}
		path := s.path("wraps", p, e.Name())
		raw, err := readFile(path)
		var t struct {
			At int64 `json:"created_at"`
		}
		if err != nil || json.Unmarshal(raw, &t) != nil {
			return nil, fmt.Errorf("unreadable wrap")
		}
		if t.At < since || t.At > until {
			continue
		}
		got = append(got, stored{path, t.At})
	}
	sort.Slice(got, func(i, j int) bool {
		if got[i].at != got[j].at {
			return got[i].at > got[j].at
		}
		return got[i].path[len(got[i].path)-69:] < got[j].path[len(got[j].path)-69:] // the id and ".json" (NIP-01)
	})
	return got[:min(limit, len(got))], nil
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
	if had != nil && !os.IsNotExist(had) {
		return had
	}
	if had != nil {
		if err := os.Rename(tmp, blob); err != nil {
			return err
		}
		syncDir(filepath.Dir(blob))
		s.bytes += n
	}
	recs, err := s.uploads(hash)
	if err == nil && len(recs[key]) > 0 {
		return nil
	}
	// More than one upload can have reserved the last record.
	if err == nil && s.records >= s.lim.Records {
		err = fmt.Errorf("record limit")
	}
	if err == nil {
		now := s.now().Unix()
		round := int64(s.lim.Round / time.Second)
		death := (now + int64(s.lim.Keep/time.Second) + round - 1) / round * round
		err = s.put(s.path("uploads", hash, fmt.Sprintf("%d-%s", death, key)), nil)
	}
	if err != nil {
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

// uploads takes one complete snapshot of live record names by signer.
// No caller treats a partial read as the last upload disappearing.
func (s *Store) uploads(hash string) (map[string][]string, error) {
	ents, err := readDir(s.path("uploads", hash))
	if err != nil {
		return nil, err
	}
	out, now := map[string][]string{}, s.now().Unix()
	for _, e := range ents {
		name := e.Name()
		if dated(recordName, name) > now {
			key := name[len(name)-64:]
			out[key] = append(out[key], name)
		}
	}
	return out, nil
}

// Open gives a blob that has a live upload on record, or nil (B7).
func (s *Store) Open(hash string) (*os.File, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	recs, err := s.uploads(hash)
	if err != nil || len(recs) == 0 {
		return nil, err
	}
	return os.OpenFile(s.path("blobs", hash), os.O_RDONLY|noatime, 0)
}

// Delete removes only this key's live records. Never infer that the
// last uploader is gone from a second, possibly incomplete read.
func (s *Store) Delete(hash, key string) (mine, any bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	recs, err := s.uploads(hash)
	if err != nil || len(recs[key]) == 0 {
		return false, len(recs) > 0, err
	}
	for _, name := range recs[key] {
		if err := os.Remove(s.path("uploads", hash, name)); err != nil {
			return false, true, err
		}
		s.records--
	}
	if len(recs) == 1 {
		path := s.path("blobs", hash)
		fi, err := os.Stat(path)
		if err != nil {
			return true, true, err
		}
		if err := os.Remove(path); err != nil {
			return true, true, err
		}
		s.bytes -= fi.Size()
		os.Remove(s.path("uploads", hash)) // only an empty directory
	}
	return true, true, nil
}

// A live upload can remove its own temp between ReadDir and Info.
func (s *Store) pruneTemp(e os.DirEntry, start bool, now time.Time) error {
	fi, err := e.Info()
	if err == nil && (start || now.Sub(fi.ModTime()) > s.lim.TempAge) {
		err = os.Remove(s.path("tmp", e.Name()))
	}
	if !start && os.IsNotExist(err) {
		return nil
	}
	return err
}

// Sweep removes what is dead, and each name of another form (R8, B8). It
// counts what stays. At the start it removes every temporary file.
func (s *Store) Sweep(start bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	ents, err := os.ReadDir(s.path("tmp"))
	if err != nil {
		return err
	}
	for _, e := range ents {
		if err := s.pruneTemp(e, start, now); err != nil {
			return err
		}
	}
	wraps, gone, err := s.prune("wraps", wrapName, now.Unix())
	if err != nil {
		return err
	}
	count := 0
	for d, n := range wraps {
		count += n
		if n == 0 {
			if err := os.Remove(s.path("wraps", d)); err != nil {
				return err
			}
		}
	}
	kept, _, err := s.prune("uploads", recordName, now.Unix())
	if err != nil {
		return err
	}
	ents, err = os.ReadDir(s.path("blobs"))
	if err != nil {
		return err
	}
	blobs, bytes, dropped, records := 0, int64(0), 0, 0
	for _, f := range ents {
		fi, err := f.Info()
		if err != nil {
			return err
		}
		if !f.Type().IsRegular() || kept[f.Name()] == 0 {
			if err := os.Remove(s.path("blobs", f.Name())); err != nil {
				return err
			}
			dropped++
		} else {
			blobs++
			bytes += fi.Size()
			records += kept[f.Name()]
			delete(kept, f.Name())
		}
	}
	for hash := range kept {
		if err := os.RemoveAll(s.path("uploads", hash)); err != nil { // a record with no file
			return err
		}
	}
	s.wraps, s.bytes, s.records = count, bytes, records
	s.log.Printf("sweep: removed %d wraps and %d blobs, holds %d wraps, %d blobs, %d bytes", gone, dropped, s.wraps, blobs, bytes)
	return nil
}

// prune removes each folder under top whose name is not 64 hex digits. In
// the others it removes each file of another form or with a time that is
// past. It gives the count of files kept in each folder.
func (s *Store) prune(top string, form *regexp.Regexp, now int64) (map[string]int, int, error) {
	kept, gone := map[string]int{}, 0
	ents, err := os.ReadDir(s.path(top))
	if err != nil {
		return nil, 0, err
	}
	for _, d := range ents {
		if !hex64.MatchString(d.Name()) {
			if err := os.RemoveAll(s.path(top, d.Name())); err != nil {
				return nil, 0, err
			}
			continue
		}
		if !d.IsDir() {
			return nil, 0, fmt.Errorf("invalid state directory")
		}
		fs, err := os.ReadDir(s.path(top, d.Name()))
		if err != nil {
			return nil, 0, err
		}
		kept[d.Name()] = 0
		for _, f := range fs {
			if !f.Type().IsRegular() || dated(form, f.Name()) <= now {
				if err := os.Remove(s.path(top, d.Name(), f.Name())); err != nil {
					return nil, 0, err
				}
				gone++
			} else {
				kept[d.Name()]++
			}
		}
	}
	return kept, gone, nil
}
