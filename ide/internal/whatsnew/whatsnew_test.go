package whatsnew

import (
	"context"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jmwri/flockdeck/docs/releases"
	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

// A release is named however a tag or build names it; a development build
// names none, and so has no notes.
func TestAReleaseIsNamedWithoutItsPrefix(t *testing.T) {
	for in, want := range map[string]string{"1.0.14": "1.0.14", "v1.0.14": "1.0.14", "ide-v1.0.14": "1.0.14", "dev": "", "": "", "1.0": "", "../v1.0.14": "", "1.0.14-rc1": ""} {
		if got := Named(in); got != want {
			t.Errorf("Named(%q) = %q, want %q", in, got, want)
		}
	}
}

// The notes of a release are its own file's, and nothing else: no other
// file is reached by a version that is not a release's.
func TestTheNotesAreTheReleasesOwn(t *testing.T) {
	files := Files{FS: fstest.MapFS{
		"v1.0.14.md": {Data: []byte("# Flockdeck v1.0.14\n")},
		"v1.0.13.md": {Data: []byte("# Flockdeck v1.0.13\n")},
		"v1.0.12.md": {Data: nil},
		"secret.md":  {Data: []byte("no")},
	}}
	if got, ok := files.Of("v1.0.14"); !ok || got != "# Flockdeck v1.0.14\n" {
		t.Fatalf("v1.0.14: %q, %v", got, ok)
	}
	for _, v := range []string{"1.0.12", "1.0.15", "dev", "secret", "../secret"} {
		if got, ok := files.Of(v); ok {
			t.Errorf("%s: %q", v, got)
		}
	}
}

// Every release's notes built into the host can be read, so a release whose
// notes were written is never shown none.
func TestEveryBuiltInReleaseHasItsNotes(t *testing.T) {
	names, err := fs.Glob(releases.Notes, "v*.md")
	if err != nil || len(names) == 0 {
		t.Fatalf("%v, %v", names, err)
	}
	for _, name := range names {
		v := strings.TrimSuffix(name, ".md")
		if got, ok := (Files{FS: releases.Notes}).Of(v); !ok || !strings.HasPrefix(got, "# ") {
			t.Errorf("%s: %v, %.40q", name, ok, got)
		}
	}
}

// A Watch device may read what changed, as any device may.
func TestAnyDeviceReadsTheHostsNotes(t *testing.T) {
	srv := api.New(api.Options{})
	Register(srv, "1.0.14", Files{FS: fstest.MapFS{"v1.0.14.md": {Data: []byte("notes")}}})
	c := apitest.Connect(t, srv, context.Background(), proto.RoleWatch)
	var got proto.WhatsNew
	if e := c.Call("app.whatsNew", proto.Empty{}, &got); e != nil || got != (proto.WhatsNew{Version: "1.0.14", Notes: "notes"}) {
		t.Fatalf("%+v, %v", got, e)
	}

	dev := api.New(api.Options{})
	Register(dev, "dev", Files{FS: releases.Notes})
	if e := apitest.Connect(t, dev, context.Background(), proto.RoleOwner).Call("app.whatsNew", proto.Empty{}, &got); e != nil || got != (proto.WhatsNew{}) {
		t.Fatalf("a development build: %+v, %v", got, e)
	}
}
