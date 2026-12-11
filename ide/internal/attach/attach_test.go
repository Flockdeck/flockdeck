package attach

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/files"
)

const png = "\x89PNG\r\n\x1a\n0000"

func save(t *testing.T, checkout, name string) string {
	t.Helper()
	path, err := Path(checkout, name, int64(len(png)))
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(checkout, path, []byte(png)); err != nil {
		t.Fatal(err)
	}
	return path
}

// A client's name for an upload cannot choose where it goes, and only an
// image of the type its name says is kept.
func TestUploadsAreCheckedAndStayInTheirFolder(t *testing.T) {
	checkout := t.TempDir()
	for _, c := range []struct {
		name string
		size int64
	}{{"a.exe", 1}, {"a.png", 0}, {"a.png", 51 << 20}} {
		if _, err := Path(checkout, c.name, c.size); err == nil {
			t.Errorf("accepted %s of %d bytes", c.name, c.size)
		}
	}
	path := save(t, checkout, `..\../shot.PNG`)
	if filepath.Dir(filepath.Dir(path)) != Dir(checkout) || !strings.HasPrefix(filepath.Base(path), "image-") {
		t.Fatalf("saved at %s", path)
	}
	if !Is(checkout, path) {
		t.Error("the upload is not one")
	}
	other, _ := Path(checkout, "b.png", 4)
	if err := Save(checkout, other, []byte("text")); err == nil {
		t.Error("saved text as an image")
	}
	for _, bad := range []string{
		filepath.Join(checkout, "README.png"),
		filepath.Join(Dir(checkout), "0123456789abcdef", "..", "..", "x.png"),
		filepath.Join(t.TempDir(), filepath.FromSlash(Folder), "0123456789abcdef", "image-a.png"),
	} {
		if err := Save(checkout, bad, []byte(png)); err == nil {
			t.Errorf("saved at %s", bad)
		}
		if Is(checkout, bad) {
			t.Errorf("%s counts as an upload", bad)
		}
	}
	data, err := os.ReadFile(filepath.Join(Dir(checkout), ".gitignore"))
	if err != nil || string(data) != "*\n" {
		t.Errorf("the folder does not ignore itself: %q %v", data, err)
	}
}

// A link in the checkout cannot lead an upload outside it, nor into
// Flockdeck's state folder.
func TestUploadsDoNotFollowLinksOut(t *testing.T) {
	checkout, outside := t.TempDir(), t.TempDir()
	link := filepath.Join(checkout, ".flockdeck")
	if runtime.GOOS == "windows" {
		// A junction needs no privilege, as a symbolic link does.
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
			t.Fatalf("mklink: %v %s", err, out)
		}
	} else if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	path, _ := Path(checkout, "a.png", int64(len(png)))
	if err := Save(checkout, path, []byte(png)); err == nil {
		t.Error("saved through a link that leads outside the checkout")
	}
	if entries, _ := os.ReadDir(outside); len(entries) > 0 {
		t.Errorf("wrote %v outside the checkout", entries)
	}
}

func TestUploadsStayOutOfTheStateFolder(t *testing.T) {
	state := t.TempDir()
	files.Protect(state)
	t.Cleanup(func() { files.Protect(filepath.Join(t.TempDir(), "none")) })
	checkout := filepath.Join(state, "project")
	if err := os.Mkdir(checkout, 0o700); err != nil {
		t.Fatal(err)
	}
	path, _ := Path(checkout, "a.png", int64(len(png)))
	if err := Save(checkout, path, []byte(png)); err == nil {
		t.Error("saved in the state folder")
	}
}

// What a task names in another checkout is copied, and the task names the
// copy; the rest of it is left alone.
func TestCarryCopiesWhatTheTaskNames(t *testing.T) {
	parent, home, helper := t.TempDir(), t.TempDir(), t.TempDir()
	shot := save(t, parent, "shot.png")
	plan := save(t, home, "plan.png")
	unnamed := save(t, parent, "unnamed.png")
	text := "See " + shot + " and " + strings.ToUpper(shot[:1]) + shot[1:] + ", not " + filepath.Join(parent, "go.mod") + "."
	got, images, err := Carry([]string{helper, parent, home}, helper, text, []string{plan})
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(Dir(helper), filepath.Base(filepath.Dir(shot)), "image-shot.png")
	want := "See " + copied + " and " + copied + ", not " + filepath.Join(parent, "go.mod") + "."
	if got != want {
		t.Errorf("text\n%q\nwant\n%q", got, want)
	}
	if want := filepath.Join(Dir(helper), filepath.Base(filepath.Dir(plan)), "image-plan.png"); len(images) != 1 || images[0] != want {
		t.Errorf("images %v, want %s", images, want)
	}
	for _, p := range []string{copied, images[0]} {
		if !Is(helper, p) {
			t.Errorf("%s was not copied", p)
		}
	}
	if Is(helper, filepath.Join(Dir(helper), filepath.Base(filepath.Dir(unnamed)), "image-unnamed.png")) {
		t.Error("copied an image the task does not name")
	}
	if again, _, err := Carry([]string{parent}, helper, text, nil); err != nil || again != want {
		t.Errorf("a second copy: %q %v", again, err)
	}
	if same, _, err := Carry([]string{parent}, parent, text, nil); err != nil || same != text {
		t.Errorf("a task in the same checkout changed: %q %v", same, err)
	}
}

// Uploads go a month after they were last changed; other folders stay.
func TestSweepRemovesOldUploads(t *testing.T) {
	checkout := t.TempDir()
	old, recent := save(t, checkout, "old.png"), save(t, checkout, "new.png")
	month := time.Now().Add(-31 * 24 * time.Hour)
	for _, p := range []string{old, filepath.Dir(old)} {
		if err := os.Chtimes(p, month, month); err != nil {
			t.Fatal(err)
		}
	}
	mine := filepath.Join(Dir(checkout), "notes")
	if err := os.Mkdir(mine, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(mine, month, month); err != nil {
		t.Fatal(err)
	}
	if err := Sweep(checkout, time.Now()); err != nil {
		t.Fatal(err)
	}
	for p, kept := range map[string]bool{filepath.Dir(old): false, filepath.Dir(recent): true, mine: true} {
		if _, err := os.Stat(p); (err == nil) != kept {
			t.Errorf("%s kept %v, want %v", p, err == nil, kept)
		}
	}
	if err := Sweep(t.TempDir(), time.Now()); err != nil {
		t.Errorf("a checkout with no uploads: %v", err)
	}
}
