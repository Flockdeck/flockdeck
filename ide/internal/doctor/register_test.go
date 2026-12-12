package doctor

import (
	"context"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

func TestOnlyAnOwnerGetsTheReport(t *testing.T) {
	srv := api.New(api.Options{})
	sources := healthy()
	sources.Claude = fakeClaude{}
	Register(srv, "v1.0.13", sources)
	var r proto.DoctorReport
	if e := apitest.Connect(t, srv, context.Background(), proto.RoleOwner).Call("host.doctor", proto.Empty{}, &r); e != nil {
		t.Fatal(e)
	}
	if r.Version != "v1.0.13" || len(r.Checks) == 0 || r.Checks[0].Status != proto.DoctorFail {
		t.Fatalf("report %+v", r)
	}
	if e := apitest.Connect(t, srv, context.Background(), proto.RoleWatch).Call("host.doctor", proto.Empty{}, &r); e == nil || e.Code != proto.CodeForbidden {
		t.Fatalf("a watch connection got %+v", e)
	}
}
