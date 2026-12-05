// Package keys keeps the API keys a project's sessions are started with. A key
// goes in and never comes back out: clients see only its name and a masked
// form. Any process of the same user can read keys.json, Claude included, which
// is documented rather than prevented.
package keys

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/store"
)

// A name is limited to Claude's own variables, so that a key cannot be PATH or
// a loader's variable. Some of Claude's own change what it runs; only the Owner
// can set one.
var name = regexp.MustCompile(`^(ANTHROPIC|CLAUDE_CODE)_[A-Z0-9_]{1,80}$`)

const (
	maxValue = 4 << 10
	maxKeys  = 200
)

type entry struct {
	Name      string `json:"name"`
	ProjectID string `json:"projectId"`
	Value     string `json:"value"`
}

// Store is keys.json.
type Store struct {
	path string
	mu   sync.Mutex
	list []entry
}

// Open reads the keys in dir.
func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "keys.json")}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &s.list); err != nil {
		// The parser's message is not carried: it can quote the file.
		return nil, errors.New("keys.json is damaged")
	}
	return s, nil
}

// save writes list, mode 0600, and keeps it only if that worked. The caller
// holds s.mu.
func (s *Store) save(list []entry) error {
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if err := store.WriteAtomic(s.path, data); err != nil {
		return err
	}
	s.list = list
	return nil
}

func (s *Store) index(n, projectID string) int {
	return slices.IndexFunc(s.list, func(e entry) bool { return e.Name == n && e.ProjectID == projectID })
}

// mask shows enough of a long key to tell two apart, and nothing of a short one.
func mask(v string) string {
	r := []rune(v)
	if len(r) < 24 {
		return "••••••••"
	}
	return string(r[:7]) + "…" + string(r[len(r)-4:])
}

// List describes the keys, without their values.
func (s *Store) List() proto.KeyList {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := proto.KeyList{Keys: []proto.Key{}}
	for _, e := range s.list {
		out.Keys = append(out.Keys, proto.Key{Name: e.Name, ProjectID: e.ProjectID, Masked: mask(e.Value)})
	}
	return out
}

// Set adds a key for a project, or replaces the one of that name.
func (s *Store) Set(n, projectID, value string) error {
	value = strings.TrimSpace(value)
	switch {
	case !name.MatchString(n):
		return api.Errorf(proto.CodeInvalid, "a name is ANTHROPIC_ or CLAUDE_CODE_ followed by capitals, digits and _")
	case value == "" || len(value) > maxValue || strings.IndexFunc(value, unicode.IsControl) >= 0:
		return api.Errorf(proto.CodeInvalid, "a key is one line of at most %d KB", maxValue>>10)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list := slices.Clone(s.list)
	if i := s.index(n, projectID); i >= 0 {
		list[i].Value = value
	} else if len(list) >= maxKeys {
		return api.Errorf(proto.CodeInvalid, "there are too many keys")
	} else {
		list = append(list, entry{n, projectID, value})
	}
	return s.save(list)
}

// Remove forgets a key.
func (s *Store) Remove(n, projectID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.index(n, projectID)
	if i < 0 {
		return api.Errorf(proto.CodeNotFound, "that key is gone")
	}
	return s.save(slices.Delete(slices.Clone(s.list), i, i+1))
}

// Env is the variables a session of a project is started with.
func (s *Store) Env(projectID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var env []string
	for _, e := range s.list {
		if e.ProjectID == projectID {
			env = append(env, e.Name+"="+e.Value)
		}
	}
	return env
}

// Register adds the keys methods. exists refuses a project that is not open,
// and record writes a change to the audit log, by name only.
func Register(srv *api.Server, s *Store, exists func(string) error, record func(ctx context.Context, action, target string)) {
	srv.Handle("keys.list", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.KeyList, error) {
		return s.List(), nil
	}))
	srv.Handle("keys.set", api.Func(func(ctx context.Context, _ *api.Conn, p proto.KeySetParams) (proto.KeyList, error) {
		if err := exists(p.ProjectID); err != nil {
			return proto.KeyList{}, err
		}
		if err := s.Set(p.Name, p.ProjectID, p.Value); err != nil {
			return proto.KeyList{}, err
		}
		record(ctx, "key_set", p.Name)
		return s.List(), nil
	}))
	// A key of a project since closed can still be removed.
	srv.Handle("keys.remove", api.Func(func(ctx context.Context, _ *api.Conn, p proto.KeyParams) (proto.KeyList, error) {
		if err := s.Remove(p.Name, p.ProjectID); err != nil {
			return proto.KeyList{}, err
		}
		record(ctx, "key_remove", p.Name)
		return s.List(), nil
	}))
}
