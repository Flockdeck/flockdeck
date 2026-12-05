package spawn

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/store"
)

// Roles is roles.json, or the built-in roles before the user changes any.
type Roles struct {
	path string
	mu   sync.Mutex
	list []proto.AgentRole
}

func defaultRoles() []proto.AgentRole {
	return []proto.AgentRole{
		{ID: "manager", Name: "manager", MaySpawn: true, Briefing: "Plan the work and delegate it to helpers with the flockdeck spawn tool. Wait for their answers and check them."},
		{ID: "worker", Name: "worker", Briefing: "Do the one task you were given, in your own working tree. Your final answer goes back to the session that started you."},
		{ID: "reviewer", Name: "reviewer", Briefing: "Read and comment only. Do not change files."},
	}
}

// OpenRoles reads the roles in dir.
func OpenRoles(dir string) (*Roles, error) {
	r := &Roles{path: filepath.Join(dir, "roles.json")}
	data, err := os.ReadFile(r.path)
	if errors.Is(err, fs.ErrNotExist) {
		r.list = defaultRoles()
		return r, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &r.list); err != nil {
		return nil, errors.New("roles.json is damaged: " + err.Error())
	}
	return r, nil
}

// List returns the roles.
func (r *Roles) List() []proto.AgentRole {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.list)
}

// Get returns one role.
func (r *Roles) Get(id string) (proto.AgentRole, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.list, func(x proto.AgentRole) bool { return x.ID == id })
	if i < 0 {
		return proto.AgentRole{}, false
	}
	return r.list[i], true
}

const (
	maxRoles    = 50
	maxBriefing = 8 << 10
)

// Find is the role with this id, or failing that this name.
func (r *Roles) Find(idOrName string) (proto.AgentRole, bool) {
	if x, ok := r.Get(idOrName); ok {
		return x, true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.list, func(x proto.AgentRole) bool { return strings.EqualFold(x.Name, idOrName) })
	if i < 0 {
		return proto.AgentRole{}, false
	}
	return r.list[i], true
}

// validModel says whether a string can be a model's name, or is empty.
func validModel(m string) bool {
	return len(m) <= 100 && !strings.HasPrefix(m, "-") && strings.IndexFunc(m, func(c rune) bool {
		return !unicode.IsLetter(c) && !unicode.IsDigit(c) && !strings.ContainsRune("-._:/[]@", c)
	}) < 0
}

// Save changes the role with x's id, or adds x when it has none.
func (r *Roles) Save(x proto.AgentRole) error {
	x.Name = strings.TrimSpace(x.Name)
	x.Briefing = strings.TrimSpace(x.Briefing)
	switch {
	case x.Name == "" || len(x.Name) > 40 || strings.IndexFunc(x.Name, unicode.IsControl) >= 0:
		return api.Errorf(proto.CodeInvalid, "a name is 1 to 40 characters on one line")
	case !validModel(x.Model):
		return api.Errorf(proto.CodeInvalid, "that is not a model name")
	case len(x.Briefing) > maxBriefing || strings.ContainsRune(x.Briefing, 0):
		return api.Errorf(proto.CodeInvalid, "a briefing is at most %d KB", maxBriefing>>10)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	list := slices.Clone(r.list)
	for _, other := range list {
		if other.ID != x.ID && strings.EqualFold(other.Name, x.Name) {
			return api.Errorf(proto.CodeConflict, "a role has that name")
		}
	}
	if x.ID == "" {
		if len(list) >= maxRoles {
			return api.Errorf(proto.CodeInvalid, "there are too many roles")
		}
		var b [8]byte
		if _, err := rand.Read(b[:]); err != nil {
			return err
		}
		x.ID = hex.EncodeToString(b[:])
		list = append(list, x)
	} else if i := slices.IndexFunc(list, func(o proto.AgentRole) bool { return o.ID == x.ID }); i >= 0 {
		list[i] = x
	} else {
		return api.Errorf(proto.CodeNotFound, "that role is gone")
	}
	return r.store(list)
}

// Delete removes a role. Sessions already running keep their briefing.
func (r *Roles) Delete(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	i := slices.IndexFunc(r.list, func(o proto.AgentRole) bool { return o.ID == id })
	if i < 0 {
		return api.Errorf(proto.CodeNotFound, "that role is gone")
	}
	return r.store(slices.Delete(slices.Clone(r.list), i, i+1))
}

// store writes list and keeps it only if that worked. The caller holds r.mu.
func (r *Roles) store(list []proto.AgentRole) error {
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	if err := store.WriteAtomic(r.path, data); err != nil {
		return err
	}
	r.list = list
	return nil
}
