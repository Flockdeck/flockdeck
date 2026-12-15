package spawn

import (
	"context"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Every team method, sent params a broken or hostile client could send,
// answers without an internal error, and one it refuses starts no helper.
func TestTeamMethodsSurviveBoundaryParams(t *testing.T) {
	team, sessions := newTeam(t, t.TempDir(), false)
	srv := api.New(api.Options{})
	Register(srv, team, func(context.Context, string, string) {})
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	started := func() int {
		sessions.mu.Lock()
		defer sessions.mu.Unlock()
		return len(sessions.started)
	}
	good := map[string]any{"projectId": "p", "id": lead.ID, "name": "Checker"}
	for _, method := range []string{"team.tree", "team.results", "team.roles.list", "team.approveSpawn", "team.roles.save", "team.roles.delete"} {
		before := started()
		c.Survives(method, apitest.Boundaries(t, method, good), func(b apitest.Boundary, e *proto.Error) {
			if now := started(); e != nil && now > before {
				t.Errorf("%s, %s: refused with %v, and a helper was started", method, b.Name, e)
			}
			before = started()
		})
	}
}
