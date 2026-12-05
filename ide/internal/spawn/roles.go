package spawn

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/jmwri/flockdeck/ide/proto"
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
