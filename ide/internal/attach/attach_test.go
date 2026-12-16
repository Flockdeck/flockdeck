package attach

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/internal/expiry"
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

// symlink makes a link, or skips the test where the account may not.
func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
}

// A repository can put a link, or a file, where the uploads or their
// .gitignore go. Each is refused, and the file it leads to is left as it was.
func TestUploadsRefuseWhatTheRepositoryPutInTheirWay(t *testing.T) {
	const precious = "precious\n"
	for _, c := range []struct {
		name  string
		plant func(t *testing.T, checkout string)
	}{
		{"the folder is a link inside the checkout", func(t *testing.T, checkout string) {
			mkdir(t, filepath.Join(checkout, ".flockdeck"))
			symlink(t, filepath.Join("..", "src"), Dir(checkout))
		}},
		{".flockdeck is a link inside the checkout", func(t *testing.T, checkout string) {
			mkdir(t, filepath.Join(checkout, "src", "attachments"))
			symlink(t, "src", filepath.Join(checkout, ".flockdeck"))
		}},
		{"the .gitignore is a link", func(t *testing.T, checkout string) {
			mkdir(t, Dir(checkout))
			symlink(t, filepath.Join("..", "..", "src", ".gitignore"), filepath.Join(Dir(checkout), ".gitignore"))
		}},
		{"the .gitignore is a hard link", func(t *testing.T, checkout string) {
			mkdir(t, Dir(checkout))
			if err := os.Link(filepath.Join(checkout, "src", ".gitignore"), filepath.Join(Dir(checkout), ".gitignore")); err != nil {
				t.Fatal(err)
			}
		}},
		{"the .gitignore is the repository's", func(t *testing.T, checkout string) {
			mkdir(t, Dir(checkout))
			writeFile(t, filepath.Join(Dir(checkout), ".gitignore"), "!*.png\n")
		}},
		{"a file is where the folder goes", func(t *testing.T, checkout string) {
			mkdir(t, filepath.Join(checkout, ".flockdeck"))
			writeFile(t, Dir(checkout), "../src\n")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			checkout := t.TempDir()
			mkdir(t, filepath.Join(checkout, "src"))
			writeFile(t, filepath.Join(checkout, "src", ".gitignore"), precious)
			c.plant(t, checkout)
			before := tree(t, checkout)
			path, _ := Path(checkout, "a.png", int64(len(png)))
			if err := Save(checkout, path, []byte(png)); err == nil {
				t.Error("saved")
			}
			if data, _ := os.ReadFile(filepath.Join(checkout, "src", ".gitignore")); string(data) != precious {
				t.Errorf("the repository's file now holds %q", data)
			}
			if after := tree(t, checkout); !slices.Equal(after, before) {
				t.Errorf("the checkout went from %q to %q", before, after)
			}
		})
	}
}

func mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
}

// tree lists what is in checkout, without following links.
func tree(t *testing.T, checkout string) []string {
	t.Helper()
	var names []string
	err := filepath.WalkDir(checkout, func(path string, _ fs.DirEntry, err error) error {
		names = append(names, path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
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

// A task may write an upload's path with forward slashes on Windows, or
// quoted with spaces in it. Each is copied, and only the path changes.
func TestCarryFindsPathsAsATaskWritesThem(t *testing.T) {
	base := t.TempDir()
	parent, helper := filepath.Join(base, "my project"), filepath.Join(base, "helper")
	mkdir(t, parent)
	mkdir(t, helper)
	shot := save(t, parent, "shot.png")
	copied := filepath.Join(Dir(helper), filepath.Base(filepath.Dir(shot)), "image-shot.png")
	for _, c := range []struct{ name, in, want string }{
		{"as saved", shot, copied},
		{"quoted", `"` + shot + `"`, `"` + copied + `"`},
		{"forward slashes", filepath.ToSlash(shot), copied},
	} {
		got, _, err := Carry([]string{parent}, helper, "see "+c.in+" now", nil)
		if err != nil || got != "see "+c.want+" now" {
			t.Errorf("%s: %q %v", c.name, got, err)
		}
	}
}

// A folder name in upper case, which Path never makes, only looks like an
// upload's path, and is left exactly as written, in the case it was written.
func TestCarryLeavesWhatItDidNotCopy(t *testing.T) {
	parent, helper := t.TempDir(), t.TempDir()
	// The upload's folder name is random hex; one of only digits reads the
	// same in capitals, so take one with a letter in it.
	var below string
	for below == "" || strings.ToUpper(below[:16]) == below[:16] {
		below, _ = filepath.Rel(Dir(parent), save(t, parent, "shot.png"))
	}
	in := "see " + filepath.Join(strings.ToUpper(Dir(parent)), strings.ToUpper(below[:16])+below[16:])
	if got, _, err := Carry([]string{parent}, helper, in, nil); err != nil || got != in {
		t.Errorf("%q became %q %v", in, got, err)
	}
}

// A path that matches only by Unicode case folding is longer in bytes than
// the folder's own. It is replaced whole by the copy's path, where names
// ignore case, or left as it is; never cut in the wrong place.
func TestCarryReplacesAMatchWhole(t *testing.T) {
	base := t.TempDir()
	parent, helper := filepath.Join(base, "users", "repo"), filepath.Join(base, "helper")
	mkdir(t, parent)
	mkdir(t, helper)
	shot := save(t, parent, "shot.png")
	in := "see " + strings.Replace(shot, "users", "u\u017fers", 1) + " now"
	copied := "see " + filepath.Join(Dir(helper), filepath.Base(filepath.Dir(shot)), "image-shot.png") + " now"
	if got, _, err := Carry([]string{parent}, helper, in, nil); err != nil || got != in && got != copied {
		t.Errorf("%q became %q %v", in, got, err)
	}
}

// A file named as an upload but with another name too, a hard link to a file
// outside the checkout, is not copied into a helper's folder.
func TestCarryCopiesNoHardLink(t *testing.T) {
	parent, helper := t.TempDir(), t.TempDir()
	save(t, parent, "real.png")
	secret := filepath.Join(t.TempDir(), "secret.png")
	writeFile(t, secret, png)
	planted := filepath.Join(Dir(parent), "0123456789abcdef", "image-a.png")
	mkdir(t, filepath.Dir(planted))
	if err := os.Link(secret, planted); err != nil {
		t.Fatal(err)
	}
	if Is(parent, planted) {
		t.Error("a hard link counts as an upload")
	}
	got, images, err := Carry([]string{parent}, helper, "see "+planted, []string{planted})
	if err != nil || got != "see "+planted || images[0] != planted {
		t.Errorf("text %q images %v %v", got, images, err)
	}
	if _, err := os.Stat(filepath.Join(Dir(helper), "0123456789abcdef")); err == nil {
		t.Error("the linked file was copied")
	}
}

// age makes the files and folders at paths a month old.
func age(t *testing.T, paths ...string) {
	t.Helper()
	month := time.Now().Add(-31 * 24 * time.Hour)
	for _, p := range paths {
		if err := os.Chtimes(p, month, month); err != nil {
			t.Fatal(err)
		}
	}
}

// tracking is a repository that tracks files.
func tracking(files ...string) Tracked {
	return func(context.Context, string, string) ([]string, error) { return files, nil }
}

// Uploads go a month after they were last changed. Other folders stay, and so
// does an upload folder the repository tracks, which is not Flockdeck's.
func TestSweepRemovesOldUploads(t *testing.T) {
	checkout := t.TempDir()
	old, recent, theirs := save(t, checkout, "old.png"), save(t, checkout, "new.png"), save(t, checkout, "theirs.png")
	mine := filepath.Join(Dir(checkout), "notes")
	mkdir(t, mine)
	age(t, old, filepath.Dir(old), theirs, filepath.Dir(theirs), mine)
	repo := tracking(".flockdeck/checks.json", Folder+"/"+filepath.Base(filepath.Dir(theirs))+"/image-theirs.png")
	seen := filepath.Join(t.TempDir(), "seen", "uploads.json")
	now := time.Now()
	if err := Sweep(context.Background(), checkout, now, repo, seen); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal("an old upload went at the first sweep to find it old")
	}
	if err := Sweep(context.Background(), checkout, now.Add(expiry.Confirm), repo, seen); err != nil {
		t.Fatal(err)
	}
	for p, kept := range map[string]bool{filepath.Dir(old): false, filepath.Dir(recent): true, filepath.Dir(theirs): true, mine: true} {
		if _, err := os.Stat(p); (err == nil) != kept {
			t.Errorf("%s kept %v, want %v", p, err == nil, kept)
		}
	}
	if _, err := os.Stat(seen); err == nil {
		t.Error("the sightings of uploads now deleted were kept")
	}
	if err := Sweep(context.Background(), t.TempDir(), time.Now(), repo, seen); err != nil {
		t.Errorf("a checkout with no uploads: %v", err)
	}
}

// When git cannot say what it tracks, nothing is deleted.
func TestSweepKeepsEverythingWhenGitFails(t *testing.T) {
	checkout := t.TempDir()
	old := save(t, checkout, "old.png")
	age(t, old, filepath.Dir(old))
	failing := func(context.Context, string, string) ([]string, error) { return nil, errors.New("git failed") }
	if err := Sweep(context.Background(), checkout, time.Now(), failing, filepath.Join(t.TempDir(), "seen.json")); err == nil {
		t.Error("no error")
	}
	if _, err := os.Stat(old); err != nil {
		t.Errorf("deleted: %v", err)
	}
}

// The uploads folder of the state directory, from before uploads went in
// checkouts, loses its uploads as they reach a month, and goes once empty.
func TestSweepFolderRemovesItOnceEmpty(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "attachments")
	old, recent := filepath.Join(dir, "0000000000000001"), filepath.Join(dir, "0000000000000002")
	for _, d := range []string{old, recent} {
		mkdir(t, d)
		writeFile(t, filepath.Join(d, "image-a.png"), png)
	}
	age(t, filepath.Join(old, "image-a.png"), old)
	seen := filepath.Join(t.TempDir(), "seen.json")
	now := time.Now()
	for _, at := range []time.Time{now, now.Add(expiry.Confirm)} {
		if err := SweepFolder(dir, at, seen); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(old); err == nil {
		t.Error("an old upload was kept")
	}
	if _, err := os.Stat(recent); err != nil {
		t.Errorf("a recent upload went: %v", err)
	}
	later := now.Add(KeepFor + time.Hour)
	for _, at := range []time.Time{later, later.Add(expiry.Confirm)} {
		if err := SweepFolder(dir, at, seen); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("the empty folder was kept")
	}
	if err := SweepFolder(dir, time.Now(), seen); err != nil {
		t.Errorf("a folder that is gone: %v", err)
	}
}

// A clock set a month forward makes a new upload look old. It is kept: only a
// second sweep expiry.Confirm after the first may take it, and a clock put
// right before then starts the wait again.
func TestAClockSetForwardDeletesNoUpload(t *testing.T) {
	checkout := t.TempDir()
	fresh := save(t, checkout, "queued.png")
	seen := filepath.Join(t.TempDir(), "seen.json")
	now := time.Now()
	ahead := now.Add(KeepFor + 24*time.Hour)
	for _, at := range []time.Time{ahead, ahead.Add(time.Minute), now.Add(time.Hour), ahead.Add(time.Hour)} {
		if err := Sweep(context.Background(), checkout, at, tracking(), seen); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(fresh); err != nil {
			t.Fatalf("at %v: the upload went", at.Sub(now))
		}
	}
}

// A .gitignore that is not Flockdeck's is refused without being read: one
// of the repository's own can be of any size.
func TestALargeGitignoreIsRefusedUnread(t *testing.T) {
	checkout := t.TempDir()
	mkdir(t, Dir(checkout))
	f, err := os.Create(filepath.Join(Dir(checkout), ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	const size = 64 << 20
	if _, err := f.WriteString(ignoreAll); err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(size); err != nil {
		t.Fatal(err)
	}
	f.Close()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	path, err := Path(checkout, "a.png", int64(len(png)))
	if err != nil {
		t.Fatal(err)
	}
	err = Save(checkout, path, []byte(png))
	runtime.ReadMemStats(&after)
	if err == nil || !strings.Contains(err.Error(), "is not Flockdeck's") {
		t.Fatalf("a large .gitignore: %v", err)
	}
	if took := after.TotalAlloc - before.TotalAlloc; took > size/16 {
		t.Errorf("checking a %d MB .gitignore took %d MB", size>>20, took>>20)
	}
}
