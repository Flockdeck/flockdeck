package term

import (
	"context"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Every terminal method, sent params a broken or hostile client could send,
// answers without an internal error, and one it refuses starts no shell.
func TestTerminalMethodsSurviveBoundaryParams(t *testing.T) {
	m := NewManager()
	defer m.CloseAll()
	dir := t.TempDir()
	srv := api.New(api.Options{})
	Register(srv, m, func(p proto.CheckoutParams) (string, error) {
		if p.ProjectID != "p1" || p.Repo != "" || p.Checkout != "" {
			return "", api.Errorf(proto.CodeNotFound, "no such project")
		}
		return dir, nil
	})
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	var open proto.Terminal
	if e := c.Call("term.open", proto.TermOpenParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p1"}, Cols: 80, Rows: 24}, &open); e != nil {
		t.Fatal(e)
	}
	good := map[string]any{"projectId": "p1", "id": open.ID, "cols": 80, "rows": 24, "data": "", "title": "t", "by": "phone"}
	for _, method := range []string{"term.list", "term.attach", "term.input", "term.resize", "term.rename", "term.open", "term.close"} {
		before := len(m.PIDs())
		c.Survives(method, apitest.Boundaries(t, method, good), func(b apitest.Boundary, e *proto.Error) {
			now := len(m.PIDs())
			if e != nil && now > before {
				t.Errorf("%s, %s: refused with %v, and a shell was started", method, b.Name, e)
			}
			// A shell a taken term.open started is closed again, so that
			// the next refusal is counted from the same number.
			if e == nil && method == "term.open" {
				for _, s := range m.Shells("p1") {
					if s.ID != open.ID {
						_ = c.Call("term.close", proto.IDParams{ID: s.ID}, nil)
					}
				}
				for _, s := range m.Shells(noProject) {
					_ = c.Call("term.close", proto.IDParams{ID: s.ID}, nil)
				}
			}
			before = len(m.PIDs())
		})
	}
}
