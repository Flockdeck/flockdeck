package term

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"slices"
	"sync"

	"github.com/jmwri/flockdeck/ide/proto"
)

// Manager holds the host's terminals.
type Manager struct {
	mu     sync.Mutex
	terms  map[string]*Term
	closed bool
	seq    uint64
}

// NewManager returns an empty Manager.
func NewManager() *Manager { return &Manager{terms: map[string]*Term{}} }

func newID() string {
	var b [8]byte
	rand.Read(b[:]) // never fails
	return "t-" + hex.EncodeToString(b[:])
}

// Marker is set in the environment of every terminal the host starts.
const Marker = "FLOCKDECK_IDE_TERMINAL"

// PIDs are the processes the terminals run.
func (m *Manager) PIDs() []int {
	m.mu.Lock()
	defer m.mu.Unlock()
	var pids []int
	for _, t := range m.terms {
		pids = append(pids, t.PID())
	}
	return pids
}

// Start runs spec on a new terminal.
func (m *Manager) Start(spec Spec) (*Term, error) {
	t, err := start(newID(), spec)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		t.Close()
		return nil, &proto.Error{Code: proto.CodeUnavailable, Message: "the host is shutting down"}
	}
	t.owner = m
	m.seq++
	t.seq = m.seq
	m.terms[t.id] = t
	m.mu.Unlock()
	return t, nil
}

// Shells returns the shells of the project, oldest first, including those whose
// process has ended and that are not closed yet.
func (m *Manager) Shells(project string) []proto.Terminal {
	m.mu.Lock()
	var found []*Term
	for _, t := range m.terms {
		if project != "" && t.project == project {
			found = append(found, t)
		}
	}
	m.mu.Unlock()
	slices.SortFunc(found, func(a, b *Term) int { return cmp.Compare(a.seq, b.seq) })
	out := make([]proto.Terminal, 0, len(found))
	for _, t := range found {
		out = append(out, t.Info())
	}
	return out
}

// Get returns the terminal with the id, or a not_found error.
func (m *Manager) Get(id string) (*Term, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.terms[id]; t != nil {
		return t, nil
	}
	return nil, &proto.Error{Code: proto.CodeNotFound, Message: "that terminal is closed"}
}

func (m *Manager) forget(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.terms, id)
}

// CloseAll closes every terminal at once and refuses new ones.
func (m *Manager) CloseAll() {
	m.mu.Lock()
	m.closed = true
	all := make([]*Term, 0, len(m.terms))
	for _, t := range m.terms {
		all = append(all, t)
	}
	m.mu.Unlock()
	var wg sync.WaitGroup
	for _, t := range all {
		wg.Go(func() { t.Close() })
	}
	wg.Wait()
}
