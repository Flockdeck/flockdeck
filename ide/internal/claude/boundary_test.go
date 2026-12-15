package claude

import (
	"context"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// knownProjects knows only its own ids, where oneProject takes any.
type knownProjects map[string]string

func (k knownProjects) Get(id string) (proto.Project, error) {
	root, ok := k[id]
	if !ok {
		return proto.Project{}, api.Errorf(proto.CodeNotFound, "no such project")
	}
	return proto.Project{ID: id, Root: root}, nil
}

func (k knownProjects) Checkout(p proto.CheckoutParams) (string, error) {
	if p.Repo != "" || p.Checkout != "" {
		return "", api.Errorf(proto.CodeNotFound, "no such checkout")
	}
	p2, err := k.Get(p.ProjectID)
	return p2.Root, err
}

// Every session method, sent params a broken or hostile client could send,
// answers without an internal error, and one it refuses starts no agent.
func TestSessionMethodsSurviveBoundaryParams(t *testing.T) {
	f := newFixture(t)
	f.o.Projects = knownProjects{"p": f.root}
	srv := api.New(api.Options{})
	Register(srv, f.Manager)
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	s := f.start(t, proto.SessionStartParams{})
	good := map[string]any{"projectId": "p", "id": s.ID, "name": "n", "text": "hi", "pinned": true}
	methods := []string{
		"claude.status", "settings.setModel", "sessions.list", "sessions.preview",
		"sessions.search", "sessions.turns", "sessions.transcript", "sessions.listEarlier",
		"sessions.stats", "sessions.attachImage", "requests.list", "requests.answer",
		"sessions.rename", "sessions.pin", "sessions.queue", "sessions.moveTo",
		"sessions.start", "sessions.resume", "sessions.restart", "sessions.end",
	}
	for _, method := range methods {
		before := f.terms.launches()
		c.Survives(method, apitest.Boundaries(t, method, good), func(b apitest.Boundary, e *proto.Error) {
			if now := f.terms.launches(); e != nil && now > before {
				t.Errorf("%s, %s: refused with %v, and an agent was started", method, b.Name, e)
			}
			before = f.terms.launches()
		})
	}
}
