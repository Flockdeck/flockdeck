package claude

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

func TestBadImagesAreRefused(t *testing.T) {
	f := newFixture(t)
	for _, p := range []proto.AttachImageParams{
		{ProjectID: "p", Name: "a.exe", Size: 1}, {ProjectID: "p", Name: "a.png", Size: proto.MaxImageSize + 1},
		{ProjectID: "p", Name: "a.png"}, {ProjectID: "../p", Name: "a.png", Size: 1}, {Name: "a.png", Size: 1},
	} {
		if _, err := f.imagePath(p); err == nil {
			t.Errorf("accepted %+v", p)
		}
	}
	png := "\x89PNG\r\n\x1a\n0000"
	path, err := f.imagePath(proto.AttachImageParams{ProjectID: "p", Name: "../../shot.PNG", Size: int64(len(png))})
	if err != nil {
		t.Fatal(err)
	}
	if err := saveImage(strings.NewReader("not an image"), path, 12); err == nil {
		t.Error("saved text as an image")
	}
	if err := saveImage(strings.NewReader(png), path, int64(len(png))); err != nil {
		t.Fatal(err)
	}
	if !f.isAttachment("p", path) || f.isAttachment("p", f.root) || f.isAttachment("other", path) {
		t.Error("attachment check")
	}
}

// Uploads are held whole in memory, so one connection may not open them
// without end.
func TestImageUploadsCountAgainstTheConnection(t *testing.T) {
	f := newFixture(t)
	srv := api.New(api.Options{})
	Register(srv, f.Manager)
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	refused := false
	for range 32 {
		e := c.Call("sessions.attachImage", proto.AttachImageParams{ProjectID: "p", Name: "a.png", Size: proto.MaxImageSize}, nil)
		if e != nil {
			if e.Code != proto.CodeUnavailable {
				t.Fatalf("refused with %+v", e)
			}
			refused = true
			break
		}
	}
	if !refused {
		t.Fatal("32 uploads of the largest image were all let through")
	}
}

func writeImage(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("\x89PNG\r\n\x1a\n0000"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Each project's sessions may read its own uploads, after a restart too, and
// the folders made before there was one per project still work.
func TestUploadsArePerProject(t *testing.T) {
	f := newFixture(t)
	mine, err := f.imagePath(proto.AttachImageParams{ProjectID: "p", Name: "a.png", Size: 12})
	if err != nil {
		t.Fatal(err)
	}
	writeImage(t, mine)
	theirs := filepath.Join(f.projectAttachments("q"), "0123456789abcdef", "image-b.png")
	writeImage(t, theirs)
	before := filepath.Join(f.attachments(), "fedcba9876543210", "image-c.png")
	writeImage(t, before)

	start := proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}}
	start.Images = []string{theirs}
	if _, err := f.Start(context.Background(), start); err == nil {
		t.Fatal("started with another project's upload")
	}
	start.Images = []string{mine, before}
	s, err := f.Start(context.Background(), start)
	if err != nil {
		t.Fatal(err)
	}
	dirs := func(argv []string) []string {
		var out []string
		for i, a := range argv {
			if a == "--add-dir" {
				out = append(out, argv[i+1])
			}
		}
		return out
	}
	if got := dirs(f.terms.started[0].spec.Argv); !slices.Equal(got, []string{f.projectAttachments("p"), filepath.Dir(before)}) {
		t.Fatalf("added %v", got)
	}
	if _, err := f.Restart(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	if got := dirs(f.terms.started[len(f.terms.started)-1].spec.Argv); !slices.Equal(got, []string{f.projectAttachments("p")}) {
		t.Fatalf("after a restart added %v", got)
	}
}

// Uploads are deleted a month after they were made, whichever layout they are
// in, when the host starts.
func TestOldUploadsAreSweptAtStart(t *testing.T) {
	f := newFixture(t)
	month := time.Now().Add(-31 * 24 * time.Hour)
	paths := map[string]bool{ // path: kept
		filepath.Join(f.projectAttachments("p"), "0000000000000001", "image-old.png"): false,
		filepath.Join(f.projectAttachments("p"), "0000000000000002", "image-new.png"): true,
		filepath.Join(f.attachments(), "0000000000000003", "image-old.png"):           false,
		filepath.Join(f.attachments(), "0000000000000004", "image-new.png"):           true,
	}
	for path, kept := range paths {
		writeImage(t, path)
		if !kept {
			for _, p := range []string{path, filepath.Dir(path)} {
				if err := os.Chtimes(p, month, month); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	if _, err := New(f.o); err != nil {
		t.Fatal(err)
	}
	for path, kept := range paths {
		_, err := os.Stat(filepath.Dir(path))
		if kept != (err == nil) {
			t.Errorf("%s: kept %v, want %v", path, err == nil, kept)
		}
	}
	if _, err := os.Stat(f.projectAttachments("p")); err != nil {
		t.Errorf("the project's folder went: %v", err)
	}
}
