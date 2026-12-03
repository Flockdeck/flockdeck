package server

import (
	"errors"
	"slices"
	"sync"

	"github.com/jmwri/flockdeck/internal/agent"
	"github.com/jmwri/flockdeck/internal/creds"
)

// keysMsg answers the API keys dialog: every visible agent that can take an API
// key, whether it has one and where that key came from. Never the key itself --
// creds.Status has nowhere to put one.
type keysMsg struct {
	Type  string         `json:"type"`
	Items []creds.Status `json:"items"`
}

// keyWrites keeps two saves from the dialog from reading the store at the same
// moment and each writing back a copy without the other's key.
var keyWrites sync.Mutex

// listKeys answers the dialog. The catalog is read on the workspace goroutine,
// like every other read of it; the key store is a file, and is read off it.
func (s *Server) listKeys(c *controlClient) {
	specs, ok := ask(s, func() []agent.Spec {
		return slices.Clone(s.ws.Catalog().Specs)
	})
	if !ok {
		return
	}
	go func() {
		defer s.surviveFor(c, "reading the API keys")
		// An agent the picker does not offer is listed only when it has a stored key, so that the
		// key can be changed or cleared; the rest are listed as the picker does.
		structuredOn := s.ws.Catalog().Structured
		listed := slices.DeleteFunc(specs, func(sp agent.Spec) bool {
			return !sp.OfferedInPicker(structuredOn) && !creds.Has(sp.ID)
		})
		items := creds.StatusAll(listed)
		// A key stored for an agent that has since left the catalog has no row
		// of its own, and a key nobody can see is a key nobody can clear.
		// A store that cannot be read makes every stored key read as not set,
		// which on the dialog is indistinguishable from never having set one --
		// until a save is refused for the same reason. It is said instead.
		names, err := creds.Names()
		if err != nil {
			c.notify("Could not read the stored keys: "+err.Error(), true)
		}
		for _, id := range names {
			if !slices.ContainsFunc(items, func(st creds.Status) bool { return st.Agent == id }) {
				items = append(items, creds.Status{Agent: id, Set: true, Source: creds.SourceStore})
			}
		}
		c.sendJSON(keysMsg{Type: "keys", Items: items})
	}()
}

// setKey stores a key typed into the dialog. What goes back says only that
// there is one: the notice names the agent, and the dialog is sent its list
// again.
func (s *Server) setKey(c *controlClient, agentID, key string) {
	if keysAtTheDesk(c) {
		return
	}
	// A key stored under an id nothing reads is one the agent never gets, and
	// the dialog would say it was saved. The id must be a catalog agent that
	// takes a key. Clearing is not held to this: a key stored for an agent
	// that has since left the catalog can still be cleared.
	if spec, ok := s.ws.Catalog().Find(agentID); !ok || !spec.TakesKey() {
		c.notify("That agent does not take a key", true)
		return
	}
	go func() {
		defer s.surviveFor(c, "saving a key")
		if !c.mayStillAct() {
			c.notify(e2eNotAllowed, true)
			return
		}
		keyWrites.Lock()
		err := creds.Set(agentID, key)
		keyWrites.Unlock()
		if errors.Is(err, creds.ErrUnusable) {
			c.notify(creds.ErrUnusable.Error(), true)
		} else if err != nil {
			c.notify("Could not save the key: "+err.Error(), true)
		} else {
			c.notify(s.savedKeyNotice(agentID), false)
		}
		s.keysChanged(c)
	}()
}

// savedKeyNotice says that a key was saved, and whether it is the one used.
//
// A key already in Flockdeck's environment comes first (creds.Resolve), so one
// saved over it is kept for later and does nothing while the variable is set.
// The dialog offers Replace… for both kinds alike, and "saved" on its own read
// as though the key just typed was now in use.
func (s *Server) savedKeyNotice(agentID string) string {
	text := "Saved the key for " + agentID
	if spec, ok := s.ws.Catalog().Find(agentID); ok {
		if st := creds.StatusOf(spec); st.Source == creds.SourceEnv {
			text += ", but " + st.Env + " in Flockdeck's environment is what is used while it is set"
		}
	}
	return text
}

// keysAtTheDesk refuses a window reached through the relay that asked to set
// or clear an API key, and reports whether it did. The relay decrypts what
// passes through it, so a key pasted on a phone would be read on its way
// there; keys are set, and cleared, on the machine that uses them.
func keysAtTheDesk(c *controlClient) bool {
	if !c.limited() {
		return false
	}
	c.notify("API keys are set on the machine Flockdeck runs on. A key typed in a window reached through the relay passes through the relay, which can read it", true)
	return true
}

// clearKey forgets a stored key.
func (s *Server) clearKey(c *controlClient, agentID string) {
	if keysAtTheDesk(c) {
		return
	}
	go func() {
		defer s.surviveFor(c, "clearing a key")
		if !c.mayStillAct() {
			c.notify(e2eNotAllowed, true)
			return
		}
		keyWrites.Lock()
		had, err := creds.Clear(agentID)
		keyWrites.Unlock()
		switch {
		case err != nil:
			c.notify("Could not clear the key: "+err.Error(), true)
		case !had:
			// Cleared from another window a moment ago, most likely, whose
			// dialog this one had not caught up with. "cleared the key" said
			// here reads as though the agent had just lost a key -- which, for
			// one from the environment, it goes on using.
			c.notify(s.noStoredKeyNotice(agentID), false)
		default:
			c.notify("Cleared the key for "+agentID, false)
		}
		s.keysChanged(c)
	}()
}

// noStoredKeyNotice says that there was no stored key to clear, and where the
// key in use comes from when it is flockdeck's environment.
func (s *Server) noStoredKeyNotice(agentID string) string {
	text := "There was no stored key for " + agentID + " to clear"
	if spec, ok := s.ws.Catalog().Find(agentID); ok {
		if st := creds.StatusOf(spec); st.Source == creds.SourceEnv {
			text += "; the key it uses is " + st.Env + " in Flockdeck's environment"
		}
	}
	return text
}

// keysChanged redraws the dialog and has the machine asked about the agents
// again: an agent that takes a key can be started exactly when it has one, so the
// picker should stop greying it out the moment it has one rather than when the
// cached answer happens to go stale.
func (s *Server) keysChanged(c *controlClient) {
	s.listKeys(c)
	s.refreshAgents()
}
