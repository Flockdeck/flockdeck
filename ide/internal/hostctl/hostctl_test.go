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

// A log that grew past what the connection may hold between its size being
// read and its text is refused as too much, and holds nothing afterwards.
func TestALogThatGrewTooMuchIsRefusedPlainly(t *testing.T) {
	l, err := hostlog.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.Write([]byte("a line\n"))
	grow := true
	readAll = func(l *hostlog.Log) ([]byte, error) {
		if grow {
			return make([]byte, 1<<30), nil
		}
		return l.All()
	}
	defer func() { readAll = (*hostlog.Log).All }()
	srv := api.New(api.Options{})
	Register(srv, "test", l)
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	if e := c.Call("host.logsDownload", proto.Empty{}, nil); e == nil || e.Code != proto.CodeUnavailable {
		t.Fatalf("got %+v, want unavailable", e)
	}
	grow = false
	if e := c.Call("host.logsDownload", proto.Empty{}, nil); e != nil {
		t.Fatalf("the next download was refused: %+v", e)
	}
}
