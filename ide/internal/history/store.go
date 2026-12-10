package history

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// DiskStore keeps versions in a folder: a log of entries, one JSON line each,
// and each distinct content once, named by its hash.
type DiskStore struct {
	dir string
	mu  sync.Mutex
}

type line struct {
	Op string `json:"op"` // add or update
	Entry
}

// OpenDisk returns the store in dir, making it if need be.
func OpenDisk(dir string) (*DiskStore, error) {
	if err := os.MkdirAll(filepath.Join(dir, "blobs"), 0o700); err != nil {
		return nil, err
	}
	return &DiskStore{dir: dir}, nil
}

func (s *DiskStore) logPath() string { return filepath.Join(s.dir, "log.jsonl") }

func (s *DiskStore) blobPath(hash string) (string, error) {
	if len(hash) < 3 || !filepath.IsLocal(hash) || hash != filepath.Base(hash) {
		return "", errors.New("history: not a content hash")
	}
	return filepath.Join(s.dir, "blobs", hash[:2], hash), nil
}

// Entries reads the log. A line that cannot be read, as from a write cut
// short, is skipped.
func (s *DiskStore) Entries() ([]Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.Open(s.logPath())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Entry
	at := map[string]int{}
	scan := bufio.NewScanner(f)
	scan.Buffer(make([]byte, 64<<10), 1<<20)
	for scan.Scan() {
		var l line
		if json.Unmarshal(scan.Bytes(), &l) != nil || l.ID == "" {
			continue
		}
		switch i, ok := at[l.ID]; {
		case l.Op == "update" && ok:
			out[i] = l.Entry
		case l.Op == "add" && !ok:
			at[l.ID] = len(out)
			out = append(out, l.Entry)
		}
	}
	return out, scan.Err()
}

func (s *DiskStore) appendLine(l line) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.logPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// Add keeps data, if it is new, then the entry.
func (s *DiskStore) Add(e Entry, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, err := s.blobPath(e.Hash)
	if err != nil {
		return err
	}
	if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
		if err := writeAtomic(p, data); err != nil {
			return err
		}
	}
	return s.appendLine(line{Op: "add", Entry: e})
}

// Update records e's new fields.
func (s *DiskStore) Update(e Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appendLine(line{Op: "update", Entry: e})
}

// Blob reads a content.
func (s *DiskStore) Blob(hash string) ([]byte, error) {
	p, err := s.blobPath(hash)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	return data, err
}

// Keep rewrites the log with keep alone and removes the contents it does not
// name.
func (s *DiskStore) Keep(keep []Entry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var buf []byte
	named := map[string]bool{}
	for _, e := range keep {
		b, err := json.Marshal(line{Op: "add", Entry: e})
		if err != nil {
			return err
		}
		buf = append(append(buf, b...), '\n')
		named[e.Hash] = true
	}
	if err := writeAtomic(s.logPath(), buf); err != nil {
		return err
	}
	return filepath.WalkDir(filepath.Join(s.dir, "blobs"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || named[d.Name()] {
			return nil
		}
		return os.Remove(p)
	})
}

func writeAtomic(p string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, p)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}
