package history

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/jmwri/flockdeck/internal/store"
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
	r := bufio.NewReaderSize(f, 64<<10)
	for {
		text, err := readLine(r, maxLine)
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		var l line
		if text == nil || json.Unmarshal(text, &l) != nil || l.ID == "" {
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
}

// maxLine is the longest log line read. An entry is a few hundred bytes; a
// longer line is damage, such as a write that left no newline before the next.
const maxLine = 1 << 20

// readLine reads the next line from r, without its newline. A line longer than
// limit is read past and returned as nil, so that one damaged line does not keep
// every version from being listed. It returns io.EOF only when nothing is left.
func readLine(r *bufio.Reader, limit int) ([]byte, error) {
	var text []byte
	tooLong := false
	for {
		chunk, err := r.ReadSlice('\n')
		if !tooLong {
			if len(text)+len(chunk) > limit+1 {
				tooLong, text = true, nil
			} else {
				text = append(text, chunk...)
			}
		}
		switch {
		case err == bufio.ErrBufferFull:
			continue
		case err == io.EOF && (len(text) > 0 || tooLong):
			// The last line, with no newline after it.
		case err != nil:
			return nil, err
		}
		if tooLong {
			return nil, nil
		}
		return bytes.TrimSuffix(text, []byte("\n")), nil
	}
}

func (s *DiskStore) appendLine(l line) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.logPath(), os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	// A write the disk had no room for may have left part of a line. This
	// one starts on a line of its own, or it would be read as that one's
	// end and lost with it.
	end := fi.Size()
	if last := make([]byte, 1); end > 0 {
		if _, err := f.ReadAt(last, end-1); err != nil {
			return err
		}
		if last[0] != '\n' {
			b = append([]byte{'\n'}, b...)
		}
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		// What part of it was written goes, so the log ends with a whole line.
		_ = f.Truncate(end)
		return err
	}
	return f.Close()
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

// writeAtomic writes data to p, making its directory first.
func writeAtomic(p string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return store.WriteAtomic(p, data)
}
