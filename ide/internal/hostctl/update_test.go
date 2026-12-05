package hostctl

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/update"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func TestOnlyThisComputerQuitsTheHost(t *testing.T) {
	local := false
	quit := make(chan struct{})
	var recorded []string
	u := Updates{
		Updater:  update.New(update.Options{Dir: t.TempDir(), Current: "dev"}),
		Sessions: func() (int, int) { return 3, 1 },
		Local:    func(context.Context) bool { return local },
		Record:   func(_ context.Context, action, _ string) { recorded = append(recorded, action) },
		Quit:     func() { close(quit) },
	}
	h := u.handlers("dev")
	call := func(method, params string) (any, error) {
		return h[method](context.Background(), nil, json.RawMessage(params))
	}

	var coded *proto.Error
	if _, err := call("host.quit", `{}`); !errors.As(err, &coded) || coded.Code != proto.CodeForbidden || len(recorded) != 0 {
		t.Fatal("a device quit the host", err)
	}
	got, err := call("host.updateStatus", `{}`)
	if s, _ := got.(proto.UpdateStatus); err != nil || s.Local || s.Open != 3 || s.Working != 1 || s.Versions == nil {
		t.Fatal(got, err)
	}
	// A build that is no release installs nothing.
	if _, err := call("host.install", `{"version":"ide-v9.0.0"}`); err == nil {
		t.Fatal("installed over a development build")
	}

	local = true
	if _, err := call("host.quit", `{}`); err != nil {
		t.Fatal(err)
	}
	select {
	case <-quit:
	case <-time.After(5 * time.Second):
		t.Fatal("did not quit")
	}
	if len(recorded) != 2 || recorded[1] != "quit" {
		t.Error("recorded", recorded)
	}
}
