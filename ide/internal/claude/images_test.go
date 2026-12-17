package claude

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/expiry"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/internal/attach"
	"github.com/jmwri/flockdeck/ide/proto"
)

const png = "\x89PNG\r\n\x1a\n0000"

func TestBadImagesAreRefused(t *testing.T) {
	f := newFixture(t)
	for _, p := range []proto.AttachImageParams{
		{ProjectID: "p", Name: "a.exe", Size: 1}, {ProjectID: "p", Name: "a.png", Size: proto.MaxImageSize + 1},
		{ProjectID: "p", Name: "a.png"}, {ProjectID: "../p", Name: "a.png", Size: 1}, {Name: "a.png", Size: 1},
		{ProjectID: "p", SessionID: "missing", Name: "a.png", Size: 1},
	} {
		if _, _, err := f.imagePath(p); err == nil {
			t.Errorf("accepted %+v", p)
		}
	}
	checkout, path, err := f.imagePath(proto.AttachImageParams{ProjectID: "p", Name: "../../shot.PNG", Size: int64(len(png))})
	if err != nil {
		t.Fatal(err)
	}
	if checkout != f.root || filepath.Dir(filepath.Dir(path)) != attach.Dir(f.root) {
		t.Fatalf("an upload before the start went to %s", path)
	}
	if err := saveImage(strings.NewReader("not an image"), checkout, path, 12); err == nil {
		t.Error("saved text as an image")
	}
	if err := saveImage(strings.NewReader(png), checkout, path, int64(len(png))); err != nil {
		t.Fatal(err)
	}
	if !f.isAttachment("p", f.root, path) || f.isAttachment("p", f.root, f.root) {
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
	if err := os.WriteFile(path, []byte(png), 0o600); err != nil {
		t.Fatal(err)
	}
}

func addedDirs(argv []string) []string {
	var out []string
	for i, a := range argv {
		if a == "--add-dir" {
			out = append(out, argv[i+1])
		}
	}
	return out
}

// An upload goes in the checkout of the session it is attached to, and a
// session with images is given no folder outside its checkout, after a
// restart neither.
func TestUploadsGoInTheSessionsCheckout(t *testing.T) {
	f := newFixture(t)
	other := t.TempDir()
	theirs := filepath.Join(attach.Dir(other), "0123456789abcdef", "image-b.png")
	writeImage(t, theirs)
	_, mine, err := f.imagePath(proto.AttachImageParams{ProjectID: "p", Name: "a.png", Size: int64(len(png))})
	if err != nil {
		t.Fatal(err)
	}
	writeImage(t, mine)

	start := proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}}
	start.Images = []string{theirs}
	if _, err := f.Start(context.Background(), start); err == nil {
		t.Fatal("started with an upload of a folder that is not the project's")
	}
	start.Images = []string{mine}
	s, err := f.Start(context.Background(), start)
	if err != nil {
		t.Fatal(err)
	}
	if got := addedDirs(f.terms.started[0].spec.Argv); len(got) > 0 {
		t.Fatalf("added %v", got)
	}
	if !slices.ContainsFunc(f.terms.started[0].spec.Argv, func(a string) bool { return strings.Contains(a, mine) }) {
		t.Error("the image is not in the prompt")
	}
	if _, err := f.Restart(context.Background(), s.ID); err != nil {
		t.Fatal(err)
	}
	if got := addedDirs(f.terms.started[1].spec.Argv); len(got) > 0 {
		t.Fatalf("after a restart added %v", got)
	}
	checkout, later, err := f.imagePath(proto.AttachImageParams{ProjectID: "p", SessionID: s.ID, Name: "c.png", Size: 1})
	if err != nil || checkout != s.Checkout || !strings.HasPrefix(later, attach.Dir(s.Checkout)) {
		t.Errorf("an upload to the session went to %s in %s: %v", later, checkout, err)
	}
}

// newRepo makes the project a git repository and returns its root.
func newRepo(t *testing.T, f *fixture) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "shop")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, root, "init", "-q")
	git(t, root, "commit", "-q", "--allow-empty", "-m", "first")
	f.o.Projects = oneProject{root}
	return root
}

// When the images cannot be copied into a new worktree, here because the
// branch has a file where their folder goes, the start fails and says the
// worktree was kept.
func TestAFailedCopySaysTheWorktreeWasKept(t *testing.T) {
	f := newFixture(t)
	root := newRepo(t, f)
	writeImage(t, attach.Dir(root))
	git(t, root, "add", "-f", ".flockdeck/attachments")
	git(t, root, "commit", "-q", "-m", "a file where the uploads go")
	if err := os.Remove(attach.Dir(root)); err != nil {
		t.Fatal(err)
	}
	_, path, err := f.imagePath(proto.AttachImageParams{ProjectID: "p", Name: "a.png", Size: int64(len(png))})
	if err != nil {
		t.Fatal(err)
	}
	if err := attach.Save(root, path, []byte(png)); err != nil {
		t.Fatal(err)
	}
	_, err = f.Start(context.Background(), proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, NewBranch: "feature", Images: []string{path}})
	var e *proto.Error
	if !errors.As(err, &e) || !strings.Contains(e.Detail, "The worktree was kept at ") {
		t.Errorf("the start said %v", err)
	}
}

// An image attached before a session that starts on a new branch is copied
// into the new worktree, and the session is given the copy; git does not see
// the uploads.
func TestUploadsFollowASessionIntoItsWorktree(t *testing.T) {
	f := newFixture(t)
	root := newRepo(t, f)
	_, path, err := f.imagePath(proto.AttachImageParams{ProjectID: "p", Name: "a.png", Size: int64(len(png))})
	if err != nil {
		t.Fatal(err)
	}
	if err := attach.Save(root, path, []byte(png)); err != nil {
		t.Fatal(err)
	}
	s := f.start(t, proto.SessionStartParams{NewBranch: "feature", Images: []string{path}})
	copied := filepath.Join(attach.Dir(s.Checkout), filepath.Base(filepath.Dir(path)), filepath.Base(path))
	if _, err := os.Stat(copied); err != nil {
		t.Fatalf("the image was not copied into the worktree: %v", err)
	}
	argv := f.terms.started[0].spec.Argv
	if prompt := argv[len(argv)-1]; prompt != copied {
		t.Errorf("the prompt is %q, want the copy %q", prompt, copied)
	}
	for _, dir := range []string{root, s.Checkout} {
		if out := git(t, dir, "status", "--porcelain", "--untracked-files=all"); out != "" {
			t.Errorf("git sees the uploads in %s:\n%s", dir, out)
		}
	}
}

// A helper in a worktree of its own reads the images its parent's task names
// from copies in that worktree.
func TestAHelpersTaskNamesCopiesOfItsParentsImages(t *testing.T) {
	f := newFixture(t)
	newRepo(t, f)
	parent := f.start(t, proto.SessionStartParams{})
	_, path, err := f.imagePath(proto.AttachImageParams{ProjectID: "p", SessionID: parent.ID, Name: "shot.png", Size: int64(len(png))})
	if err != nil {
		t.Fatal(err)
	}
	writeImage(t, path)
	task := "Fix what " + path + " shows. Leave " + filepath.Join(parent.Checkout, "README") + " alone."
	p := proto.SessionStartParams{CheckoutParams: proto.CheckoutParams{ProjectID: "p"}, NewBranch: "helper", Prompt: task}
	h, err := f.StartHelper(context.Background(), p, parent.ID)
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(attach.Dir(h.Checkout), filepath.Base(filepath.Dir(path)), "image-shot.png")
	want := "Fix what " + copied + " shows. Leave " + filepath.Join(parent.Checkout, "README") + " alone."
	argv := f.terms.started[1].spec.Argv
	if got := argv[len(argv)-1]; got != want {
		t.Errorf("the task is\n%q\nwant\n%q", got, want)
	}
	if _, err := os.Stat(copied); err != nil {
		t.Fatalf("the image was not copied: %v", err)
	}
	if got := addedDirs(argv); len(got) > 0 {
		t.Errorf("the helper was given %v", got)
	}
}

// Uploads are deleted a month after they were made, in the checkouts of the
// saved sessions, when the host starts. The folder uploads went in before
// they went in checkouts is removed.
func TestOldUploadsAreSweptAtStart(t *testing.T) {
	f := newFixture(t)
	f.start(t, proto.SessionStartParams{})
	old := filepath.Join(f.o.StateDir, "attachments")
	month := time.Now().Add(-31 * 24 * time.Hour)
	paths := map[string]bool{ // path: kept
		filepath.Join(attach.Dir(f.root), "0000000000000001", "image-old.png"): false,
		filepath.Join(attach.Dir(f.root), "0000000000000002", "image-new.png"): true,
		// In the state directory, from before uploads went in checkouts.
		filepath.Join(old, "p-p", "0000000000000003", "image-old.png"): false,
		filepath.Join(old, "p-p", "0000000000000004", "image-new.png"): true,
		filepath.Join(old, "0000000000000005", "image-old.png"):        false,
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
	sweepAtStart(t, f, time.Now())
	for path, kept := range paths {
		_, err := os.Stat(filepath.Dir(path))
		if kept != (err == nil) {
			t.Errorf("%s: kept %v, want %v", path, err == nil, kept)
		}
	}
	// Once its last upload is old, the state directory's folder goes.
	if err := os.Chtimes(filepath.Join(old, "p-p", "0000000000000004"), month, month); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(filepath.Join(old, "p-p", "0000000000000004", "image-new.png"), month, month); err != nil {
		t.Fatal(err)
	}
	sweepAtStart(t, f, time.Now())
	if _, err := os.Stat(old); err == nil {
		t.Error("the old uploads folder in the state directory was kept")
	}
}

// Loading the saved sessions leaves their old uploads alone: sweeping a
// checkout that holds one asks git, a tenth of a second each on Windows, and
// the host does that after it can answer.
func TestNewLeavesOldUploadsForLater(t *testing.T) {
	f := newFixture(t)
	f.start(t, proto.SessionStartParams{})
	path := filepath.Join(attach.Dir(f.root), "0000000000000001", "image-old.png")
	writeImage(t, path)
	month := time.Now().Add(-31 * 24 * time.Hour)
	for _, p := range []string{path, filepath.Dir(path)} {
		if err := os.Chtimes(p, month, month); err != nil {
			t.Fatal(err)
		}
	}
	f.written()
	m, err := New(f.o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("New swept the upload: %v", err)
	}
	now := time.Now()
	for _, at := range []time.Time{now, now.Add(expiry.Confirm)} {
		m.clock = func() time.Time { return at }
		m.SweepUploads(context.Background())
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("SweepUploads kept the old upload")
	}
}

// sweepAtStart starts a host at at, and again expiry.Confirm later: an old
// upload goes at the second sweep to find it old.
func sweepAtStart(t *testing.T, f *fixture, at time.Time) {
	t.Helper()
	f.written()
	for _, now := range []time.Time{at, at.Add(expiry.Confirm)} {
		m, err := New(f.o)
		if err != nil {
			t.Fatal(err)
		}
		m.clock = func() time.Time { return now }
		m.SweepUploads(context.Background())
	}
}

// What sweeps found of a checkout that is gone, a helper's removed worktree
// say, goes once it is as old as an upload kept; what a sweep still writes
// stays.
func TestWhatSweepsFoundOfAGoneCheckoutGoes(t *testing.T) {
	f := newFixture(t)
	f.start(t, proto.SessionStartParams{})
	path := filepath.Join(attach.Dir(f.root), "0000000000000001", "image-old.png")
	writeImage(t, path)
	month := time.Now().Add(-31 * 24 * time.Hour)
	for _, p := range []string{path, filepath.Dir(path)} {
		if err := os.Chtimes(p, month, month); err != nil {
			t.Fatal(err)
		}
	}
	gone := f.uploadsSeen(filepath.Join(f.root, "removed-worktree"))
	if err := os.MkdirAll(filepath.Dir(gone), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gone, []byte(`{"0000000000000009":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(gone, month, month); err != nil {
		t.Fatal(err)
	}
	f.SweepUploads(context.Background())
	if _, err := os.Stat(gone); err == nil {
		t.Error("what was found of a gone checkout was kept")
	}
	if _, err := os.Stat(f.uploadsSeen(f.root)); err != nil {
		t.Errorf("what was found of the session's checkout: %v", err)
	}
}
