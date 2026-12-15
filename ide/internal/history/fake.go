package history

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
)

// FakeSource is a Source held in memory, for tests.
type FakeSource struct {
	mu      sync.Mutex
	Files   map[string][]byte    // dir + "|" + rel
	Ignore  map[string]bool      // rel
	Head    map[string][]byte    // the commit's files, dir + "|" + rel
	Times   map[string]time.Time // when files were written, dir + "|" + rel
	Reflog  map[string][]RefMove // dir to HEAD's moves, newest first
	Asked   map[string]int       // dir, or dir + "|" + repo, to how often Modified was called
	Folders map[string][]string  // dir to its repositories, when a folder of them
	Refused error                // what Write answers, if set
}

// NewFakeSource returns an empty FakeSource.
func NewFakeSource() *FakeSource {
	return &FakeSource{Files: map[string][]byte{}, Ignore: map[string]bool{}, Head: map[string][]byte{}, Times: map[string]time.Time{}, Reflog: map[string][]RefMove{}, Asked: map[string]int{}, Folders: map[string][]string{}}
}

func key(dir, rel string) string { return dir + "|" + rel }

// Put sets a file's contents; nil removes it.
func (f *FakeSource) Put(dir, rel string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if data == nil {
		delete(f.Files, key(dir, rel))
		return
	}
	f.Files[key(dir, rel)] = data
}

// Get returns a file's contents, or nil.
func (f *FakeSource) Get(dir, rel string) []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Files[key(dir, rel)]
}

func (f *FakeSource) Read(dir, rel string) ([]byte, error) {
	if b := f.Get(dir, rel); b != nil {
		return b, nil
	}
	return nil, errors.New("no such file")
}

func (f *FakeSource) Exists(dir, rel string) bool { return f.Get(dir, rel) != nil }

func (f *FakeSource) Ignored(_ string, rels []string) map[string]bool {
	out := map[string]bool{}
	for _, r := range rels {
		if f.Ignore[r] {
			out[r] = true
		}
	}
	return out
}

func (f *FakeSource) Write(dir, rel, expected string, data []byte) error {
	if f.Refused != nil {
		return f.Refused
	}
	now := f.Get(dir, rel)
	if (now == nil && expected != "") || (now != nil && f.Version(now) != expected) {
		return errors.New("the file changed on disk")
	}
	f.Put(dir, rel, data)
	return nil
}

// Commit sets a file's contents in the commit.
func (f *FakeSource) Commit(dir, rel string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Head[key(dir, rel)] = data
}

// Repos is what Folders says of dir.
func (f *FakeSource) Repos(dir string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Folders[dir]
}

func (f *FakeSource) Modified(dir, repo string) (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	asked := dir
	if repo != "" {
		asked = key(dir, repo)
	}
	f.Asked[asked]++
	out := map[string]string{}
	for k, head := range f.Head {
		d, rel, _ := strings.Cut(k, "|")
		if repo != "" && !strings.HasPrefix(rel, repo+"/") {
			continue
		}
		if now, ok := f.Files[k]; d == dir && ok && !bytes.Equal(now, head) {
			out[rel] = f.Version(now)
		}
	}
	return out, nil
}

func (f *FakeSource) Committed(dir string, rels []string) (map[string][]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string][]byte{}
	for _, rel := range rels {
		if data, ok := f.Head[key(dir, rel)]; ok && len(data) <= MaxSize {
			out[rel] = data
		}
	}
	return out, nil
}

// Touch sets when a file was written.
func (f *FakeSource) Touch(dir, rel string, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Times[key(dir, rel)] = at
}

func (f *FakeSource) ModTime(dir, rel string) (time.Time, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, ok := f.Times[key(dir, rel)]
	return at, ok
}

func (f *FakeSource) Moves(dir string, since time.Time) ([]RefMove, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []RefMove
	for _, m := range f.Reflog[dir] {
		if !m.Moved.Before(since) {
			out = append(out, m)
		}
	}
	return out, nil
}

func (f *FakeSource) Version(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
