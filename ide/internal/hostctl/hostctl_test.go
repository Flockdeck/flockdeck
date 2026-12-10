package hostctl

import (
	"context"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/hostlog"
	"github.com/jmwri/flockdeck/ide/proto"
)

// Each download holds the whole log until the client takes it, so downloads
// count against what one connection may hold.
func TestLogDownloadsCountAgainstTheConnection(t *testing.T) {
	l, err := hostlog.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	line := []byte(strings.Repeat("a log line ", 1000) + "\n")
	for l.Size() < 20<<20 {
		l.Write(line)
	}
	srv := api.New(api.Options{})
	Register(srv, "test", l)
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	for i := range 10 {
		e := c.Call("host.logsDownload", proto.Empty{}, nil)
		if e == nil {
			continue
		}
		if e.Code != proto.CodeUnavailable || i == 0 {
			t.Fatalf("download %d refused with %+v", i, e)
		}
		return
	}
	t.Fatal("10 downloads of a 20 MB log were all let through")
}
