// Package logstore keeps per-replica container logs on disk so the dashboard
// can read history for retired deployments, search it, and prune it after the
// retention window. One node only sees its own replicas; the API fans out to
// peers for a cluster-wide view.
package logstore

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Meta identifies a log file's replica and its placement.
type Meta struct {
	ServiceID    string `json:"service_id"`
	DeploymentID string `json:"deployment_id"`
	ReplicaID    string `json:"replica_id"`
	MachineID    string `json:"machine_id"`
}

// Entry is one retained log line.
type Entry struct {
	Time time.Time
	Meta
	Stream string
	Line   string
}

// Filter selects retained log lines.
type Filter struct {
	ServiceID    string
	DeploymentID string
	ReplicaID    string
	Query        string
	Since        time.Time
	Until        time.Time
}

type fileLine struct {
	Time   int64  `json:"t"`
	Stream string `json:"s"`
	Line   string `json:"l"`
}

type fileRef struct {
	path         string
	metaPath     string
	serviceID    string
	deploymentID string
	replicaID    string
}

// Store is a disk-backed log archive.
type Store struct {
	root string
	mu   sync.Mutex
}

// Open creates the archive directory.
func Open(root string) (*Store, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	return &Store{root: root}, nil
}

// Root reports the archive root (tests).
func (s *Store) Root() string { return s.root }

func safeID(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return "_"
	}
	var b strings.Builder
	for _, r := range v {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

func (s *Store) ref(meta Meta) fileRef {
	service := safeID(meta.ServiceID)
	deployment := safeID(meta.DeploymentID)
	replica := safeID(meta.ReplicaID)
	dir := filepath.Join(s.root, service, deployment)
	return fileRef{
		path:         filepath.Join(dir, replica+".log"),
		metaPath:     filepath.Join(dir, replica+".meta.json"),
		serviceID:    meta.ServiceID,
		deploymentID: meta.DeploymentID,
		replicaID:    meta.ReplicaID,
	}
}

func (s *Store) refFromPath(path string) (fileRef, bool) {
	rel, err := filepath.Rel(s.root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return fileRef{}, false
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if len(parts) != 3 || !strings.HasSuffix(parts[2], ".log") {
		return fileRef{}, false
	}
	return fileRef{
		path:         path,
		metaPath:     filepath.Join(s.root, parts[0], parts[1], strings.TrimSuffix(parts[2], ".log")+".meta.json"),
		serviceID:    parts[0],
		deploymentID: parts[1],
		replicaID:    strings.TrimSuffix(parts[2], ".log"),
	}, true
}

// AppendBatch appends entries to one replica's file, creating directories and
// the sidecar metadata on first write.
func (s *Store) AppendBatch(meta Meta, entries []Entry) error {
	if len(entries) == 0 {
		return nil
	}
	ref := s.ref(meta)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(ref.path), 0o700); err != nil {
		return err
	}
	if err := s.writeMeta(ref, meta); err != nil {
		return err
	}
	f, err := os.OpenFile(ref.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	for _, e := range entries {
		if e.Time.IsZero() {
			e.Time = time.Now()
		}
		if err := enc.Encode(fileLine{Time: e.Time.UnixNano(), Stream: e.Stream, Line: e.Line}); err != nil {
			return err
		}
	}
	return w.Flush()
}

func (s *Store) writeMeta(ref fileRef, meta Meta) error {
	data, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	if existing, err := os.ReadFile(ref.metaPath); err == nil && string(existing) == string(data) {
		return nil
	}
	return os.WriteFile(ref.metaPath, data, 0o600)
}

// LastTime returns the newest retained line time for a replica.
func (s *Store) LastTime(meta Meta) (time.Time, bool, error) {
	e, ok, err := lastEntry(s.ref(meta).path)
	if err != nil || !ok {
		return time.Time{}, false, err
	}
	return e.Time, true, nil
}

func lastEntry(path string) (Entry, bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Entry{}, false, nil
	}
	if err != nil {
		return Entry{}, false, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return Entry{}, false, err
	}
	n := st.Size()
	if n > 64*1024 {
		n = 64 * 1024
	}
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, st.Size()-n); err != nil && !errors.Is(err, io.EOF) {
		return Entry{}, false, err
	}
	lines := strings.Split(strings.TrimRight(string(buf), "\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		var fl fileLine
		if json.Unmarshal([]byte(lines[i]), &fl) == nil {
			return Entry{Time: time.Unix(0, fl.Time), Stream: fl.Stream, Line: fl.Line}, true, nil
		}
	}
	return Entry{}, false, nil
}

func (s *Store) filesFor(f Filter) ([]fileRef, error) {
	root := filepath.Join(s.root, safeID(f.ServiceID))
	if f.ServiceID == "" {
		return nil, errors.New("logstore: service_id is required")
	}
	var out []fileRef
	add := func(path string, d os.DirEntry) {
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".log") {
			return
		}
		ref, ok := s.refFromPath(path)
		if !ok {
			return
		}
		if f.DeploymentID != "" && ref.deploymentID != safeID(f.DeploymentID) {
			return
		}
		if f.ReplicaID != "" && ref.replicaID != safeID(f.ReplicaID) {
			return
		}
		out = append(out, ref)
	}
	if f.DeploymentID != "" {
		dir := filepath.Join(root, safeID(f.DeploymentID))
		ents, err := os.ReadDir(dir)
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		for _, d := range ents {
			add(filepath.Join(dir, d.Name()), d)
		}
		return out, nil
	}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		add(path, d)
		return nil
	})
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return out, err
}

// collectFile reads a file and returns up to limit matching entries (oldest
// first) plus the total number of matches seen.
func collectFile(ref fileRef, f Filter, limit int) ([]Entry, int, error) {
	fh, err := os.Open(ref.path)
	if err != nil {
		return nil, 0, err
	}
	defer fh.Close()
	meta := Meta{ServiceID: ref.serviceID, DeploymentID: ref.deploymentID, ReplicaID: ref.replicaID}
	if b, err := os.ReadFile(ref.metaPath); err == nil {
		var m Meta
		if json.Unmarshal(b, &m) == nil {
			m.ServiceID, m.DeploymentID, m.ReplicaID = ref.serviceID, ref.deploymentID, ref.replicaID
			meta = m
		}
	}
	q := strings.ToLower(strings.TrimSpace(f.Query))
	var out []Entry
	total := 0
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 64*1024), 8<<20)
	for sc.Scan() {
		var fl fileLine
		if json.Unmarshal(sc.Bytes(), &fl) != nil {
			continue
		}
		t := time.Unix(0, fl.Time)
		if !f.Since.IsZero() && t.Before(f.Since) {
			continue
		}
		if !f.Until.IsZero() && t.After(f.Until) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(fl.Line), q) {
			continue
		}
		total++
		e := Entry{Time: t, Meta: meta, Stream: fl.Stream, Line: fl.Line}
		if limit > 0 && len(out) >= limit {
			out = append(out[1:], e)
		} else {
			out = append(out, e)
		}
	}
	return out, total, sc.Err()
}

// Replay sends up to tail matching entries, oldest first. tail must be > 0.
func (s *Store) Replay(f Filter, tail int, fn func(Entry) error) error {
	if tail <= 0 {
		tail = 1000
	}
	refs, err := s.filesFor(f)
	if err != nil {
		return err
	}
	var all []Entry
	for _, ref := range refs {
		entries, _, err := collectFile(ref, f, tail)
		if err != nil {
			continue
		}
		all = append(all, entries...)
	}
	sortEntries(all, false)
	if len(all) > tail {
		all = all[len(all)-tail:]
	}
	for _, e := range all {
		if err := fn(e); err != nil {
			return err
		}
	}
	return nil
}

// Search returns up to limit matching entries, newest first.
func (s *Store) Search(f Filter, limit int) ([]Entry, bool, error) {
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	refs, err := s.filesFor(f)
	if err != nil {
		return nil, false, err
	}
	var all []Entry
	truncated := false
	for _, ref := range refs {
		entries, total, err := collectFile(ref, f, limit)
		if err != nil {
			continue
		}
		if total > len(entries) {
			truncated = true
		}
		all = append(all, entries...)
	}
	sortEntries(all, true)
	if len(all) > limit {
		all = all[:limit]
		truncated = true
	}
	return all, truncated, nil
}

func sortEntries(entries []Entry, desc bool) {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Time.Equal(entries[j].Time) {
			if entries[i].ReplicaID == entries[j].ReplicaID {
				return entries[i].Line < entries[j].Line
			}
			return entries[i].ReplicaID < entries[j].ReplicaID
		}
		if desc {
			return entries[i].Time.After(entries[j].Time)
		}
		return entries[i].Time.Before(entries[j].Time)
	})
}

// Prune removes files whose last write is older than maxAge. Replicas in
// active are currently running and are never removed.
func (s *Store) Prune(maxAge time.Duration, active map[string]bool, now time.Time) error {
	if maxAge <= 0 {
		return nil
	}
	cutoff := now.Add(-maxAge)
	s.mu.Lock()
	defer s.mu.Unlock()
	var dirs []string
	err := filepath.WalkDir(s.root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, path)
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".log") {
			return nil
		}
		ref, ok := s.refFromPath(path)
		if !ok || active[ref.replicaID] {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.ModTime().Before(cutoff) {
			return nil
		}
		_ = os.Remove(path)
		_ = os.Remove(ref.metaPath)
		return nil
	})
	if err != nil {
		return err
	}
	// Remove empty directories, deepest first.
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, dir := range dirs {
		if dir == s.root {
			continue
		}
		if ents, err := os.ReadDir(dir); err == nil && len(ents) == 0 {
			_ = os.Remove(dir)
		}
	}
	return nil
}

// Count returns the number of retained files (tests/diagnostics).
func (s *Store) Count() int {
	n := 0
	_ = filepath.WalkDir(s.root, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(d.Name(), ".log") {
			n++
		}
		return nil
	})
	return n
}

// String describes the archive root (diagnostics).
func (s *Store) String() string { return fmt.Sprintf("logstore(%s)", s.root) }
