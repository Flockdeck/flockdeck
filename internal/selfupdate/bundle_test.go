package selfupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// newBundle is the files of a Flockdeck.app's Contents, relative to it, with
// bodies that name the version they belong to.
func newBundle(version string) map[string]string {
	return map[string]string{
		"Info.plist":                   version + " plist",
		"MacOS/" + binaryName:          version + " program",
		"MacOS/flockdeck-app":          version + " window",
		"Resources/Flockdeck.icns":     version + " icon",
		"_CodeSignature/CodeResources": version + " seal",
		"Resources/only-in-" + version: "",
	}
}

// writeTree writes files, relative paths with forward slashes, under root.
func writeTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, body := range files {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

// readTree reads every file under root, by its path relative to root with
// forward slashes.
func readTree(t *testing.T, root string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		body, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		got[filepath.ToSlash(rel)] = string(body)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func sameTree(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// A macOS release's archive holds Flockdeck.app. Its whole Contents folder
// is staged, the binary and window recorded as the ones inside it, and
// nothing outside the bundle, or climbing out of it, is written.
func TestStageUnpacksTheBundle(t *testing.T) {
	withCompanion(t)
	files := map[string]string{"LICENSE": "licence", "ai.flockdeck.host.plist": "agent",
		"Flockdeck.app/Contents/../../escaped": "out"}
	for rel, body := range newBundle("new") {
		files["Flockdeck.app/Contents/"+rel] = body
	}
	name, archive := buildArchiveOf(t, files)
	h := sha256.Sum256(archive)
	srv := releaseServer(t, name, archive, hex.EncodeToString(h[:]))

	dir := t.TempDir()
	p, err := Stage(context.Background(), fetchRelease(t, srv.URL+"/release"), dir)
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}
	if got := readTree(t, p.Bundle); !sameTree(got, newBundle("new")) {
		t.Errorf("staged bundle = %v", got)
	}
	if got, _ := os.ReadFile(p.Binary); string(got) != "new program" || !strings.HasPrefix(p.Binary, p.Bundle) {
		t.Errorf("binary %s = %q, want the one in the bundle", p.Binary, got)
	}
	if got, _ := os.ReadFile(p.Companion); string(got) != "new window" || !strings.HasPrefix(p.Companion, p.Bundle) {
		t.Errorf("companion %s = %q, want the one in the bundle", p.Companion, got)
	}
	if loaded, ok := Load(dir); !ok || loaded.Bundle != p.Bundle {
		t.Errorf("Load = %+v, %v; want the bundle recorded", loaded, ok)
	}
	if _, err := os.Stat(filepath.Join(dir, "escaped")); err == nil {
		t.Error("a member climbing out of the bundle was written")
	}
}

// stageBundle stages a new bundle under dir, as Stage leaves it.
func stageBundle(t *testing.T, dir string) {
	t.Helper()
	staged := filepath.Join(dir, "staging", "Contents")
	writeTree(t, staged, newBundle("new"))
	p := &Pending{Version: "v9.9.9", Bundle: staged,
		Binary:    filepath.Join(staged, "MacOS", binaryName),
		Companion: filepath.Join(staged, "MacOS", "flockdeck-app")}
	if err := recordAt(dir, p); err != nil {
		t.Fatal(err)
	}
}

// installBundle installs the old bundle under a folder of its own and
// returns its Contents folder and the program in it.
func installBundle(t *testing.T) (contents, exe string) {
	t.Helper()
	contents = filepath.Join(t.TempDir(), "Flockdeck.app", "Contents")
	writeTree(t, contents, newBundle("old"))
	return contents, filepath.Join(contents, "MacOS", binaryName)
}

// A program running from Flockdeck.app has the bundle's whole Contents
// replaced, so the plist, signature and icon go in with the programs and a
// file only the old release had goes. What was moved aside is swept at the
// next start.
func TestApplyReplacesTheWholeBundle(t *testing.T) {
	withCompanion(t)
	dir := t.TempDir()
	contents, exe := installBundle(t)
	stageBundle(t, dir)

	if err := Apply(dir, exe); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := readTree(t, contents); !sameTree(got, newBundle("new")) {
		t.Errorf("installed bundle = %v", got)
	}
	if _, ok := Load(dir); ok {
		t.Error("the update is still staged after it went in")
	}
	if _, err := os.Stat(contents + ".old"); err != nil {
		t.Errorf("the old Contents was not moved aside: %v", err)
	}
	Sweep(exe)
	for _, left := range []string{contents + ".old", contents + ".new"} {
		if _, err := os.Stat(left); err == nil {
			t.Errorf("Sweep left %s", left)
		}
	}
}

// A failure part-way leaves the installed bundle whole and the update
// staged: the new Contents that cannot be renamed into place has the old one
// put back, and one that cannot even be moved aside changes nothing. The
// renames are the way taken where the system cannot swap the two folders, so
// the swap is refused too; on macOS it would otherwise go round them.
func TestApplyLeavesTheBundleWholeWhenItFails(t *testing.T) {
	withCompanion(t)
	for _, failing := range []string{"Contents.new", "Contents"} {
		t.Run("renaming "+failing, func(t *testing.T) {
			dir := t.TempDir()
			contents, exe := installBundle(t)
			stageBundle(t, dir)
			oldExchange := exchange
			exchange = func(a, b string) error { return errors.New("not supported") }
			t.Cleanup(func() { exchange = oldExchange })
			old := rename
			rename = func(src, dst string) error {
				if filepath.Base(src) == failing {
					return errors.New("refused")
				}
				return old(src, dst)
			}
			t.Cleanup(func() { rename = old })

			if err := Apply(dir, exe); err == nil {
				t.Fatal("Apply succeeded with the rename refused")
			}
			if got := readTree(t, contents); !sameTree(got, newBundle("old")) {
				t.Errorf("installed bundle = %v, want the old one whole", got)
			}
			if _, err := os.Stat(contents + ".new"); err == nil {
				t.Error("the copy of the new Contents was left beside the bundle")
			}
			if _, ok := Load(dir); !ok {
				t.Error("the update is no longer staged for the next attempt")
			}
		})
	}
}

// An installation with the programs in a folder of their own, rather than a
// bundle, takes the programs out of a staged bundle as it always took them,
// and nothing else is written there.
func TestApplyToAFlatInstallTakesTheProgramsFromTheBundle(t *testing.T) {
	companion := withCompanion(t)
	dir, install := t.TempDir(), t.TempDir()
	exe, window := filepath.Join(install, binaryName), filepath.Join(install, companion)
	writeTree(t, install, map[string]string{binaryName: "old program", companion: "old window"})
	stageBundle(t, dir)

	if err := Apply(dir, exe); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	Sweep(exe)
	want := map[string]string{binaryName: "new program", companion: "new window"}
	if got := readTree(t, install); !sameTree(got, want) {
		t.Errorf("installation = %v, want %v", got, want)
	}
	if got, _ := os.ReadFile(window); string(got) != "new window" {
		t.Errorf("window = %q", got)
	}
}

// A program running from Flockdeck.app is never replaced by a release that
// is a single program: writing it into the bundle would break the bundle's
// signature. The update is refused with what to do instead, the bundle is
// left as it was, and the staged update, which can never go in, is removed.
func TestApplyRefusesAProgramWithoutABundleInsideABundle(t *testing.T) {
	withCompanion(t)
	dir, flat := t.TempDir(), t.TempDir()
	contents, exe := installBundle(t)
	writeTree(t, flat, map[string]string{binaryName: "new program"})
	if err := recordAt(dir, &Pending{Version: "v1.0.0", Binary: filepath.Join(flat, binaryName)}); err != nil {
		t.Fatal(err)
	}

	err := Apply(dir, exe)
	if err == nil || err.Error() != ErrNotABundle.Error() {
		t.Fatalf("Apply: %v, want %v", err, ErrNotABundle)
	}
	if got := readTree(t, contents); !sameTree(got, newBundle("old")) {
		t.Errorf("installed bundle = %v, want the old one whole", got)
	}
	if _, ok := Load(dir); ok {
		t.Error("an update that cannot go in is still staged")
	}
}

// Where the system can swap two folders in one step, the bundle always holds
// a whole Contents folder: a crash or a power cut at any moment of an update
// leaves the old release or the new one, never a bundle that cannot start.
func TestApplyNeverLeavesTheBundleWithoutItsContents(t *testing.T) {
	withCompanion(t)
	dir := t.TempDir()
	contents, exe := installBundle(t)
	stageBundle(t, dir)
	whole := func(step string) {
		if _, err := os.Stat(exe); err != nil {
			t.Errorf("the bundle had no program %s", step)
		}
	}
	checkEachRename(t, whole)
	old := exchange
	// Stands in for the system's swap, which no step can be seen inside.
	exchange = func(a, b string) error {
		whole("before the swap")
		aside := a + ".swap"
		for _, r := range [][2]string{{a, aside}, {b, a}, {aside, b}} {
			if err := os.Rename(r[0], r[1]); err != nil {
				return err
			}
		}
		whole("after the swap")
		return nil
	}
	t.Cleanup(func() { exchange = old })

	if err := Apply(dir, exe); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := readTree(t, contents); !sameTree(got, newBundle("new")) {
		t.Errorf("installed bundle = %v", got)
	}
	Sweep(exe)
	if left, _ := filepath.Glob(contents + ".*"); len(left) > 0 {
		t.Errorf("Sweep left %v", left)
	}
}

// A system that refuses to swap (a volume that cannot) has the bundle
// swapped the other way, by two renames.
func TestApplySwapsTheBundleWhereTheSystemCannot(t *testing.T) {
	withCompanion(t)
	dir := t.TempDir()
	contents, exe := installBundle(t)
	stageBundle(t, dir)
	old := exchange
	exchange = func(a, b string) error { return errors.New("not supported") }
	t.Cleanup(func() { exchange = old })

	if err := Apply(dir, exe); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got := readTree(t, contents); !sameTree(got, newBundle("new")) {
		t.Errorf("installed bundle = %v", got)
	}
}

// linkFolder makes link lead to the folder target: a junction on Windows,
// where making a symbolic link needs a right this account may not have, and
// a symbolic link elsewhere. It skips the test where neither can be made.
func linkFolder(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Skipf("cannot make a junction: %v %s", err, out)
		}
		return
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot make a link: %v", err)
	}
}

// sameFolder says whether a and b are one folder, however each is reached.
func sameFolder(a, b string) bool {
	fa, err := os.Stat(a)
	if err != nil {
		return false
	}
	fb, err := os.Stat(b)
	return err == nil && os.SameFile(fa, fb)
}

// Apply writes beside the program a link leads to, or for a program in an
// app bundle, beside the bundle's Contents, so that is the folder WritesIn
// gives, for an update to check before it downloads anything.
func TestWritesInIsTheFolderApplyWritesIn(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	flat := filepath.Join(root, "flat")
	app := filepath.Join(root, "Flockdeck.app")
	writeTree(t, flat, map[string]string{binaryName: "program"})
	writeTree(t, filepath.Join(app, "Contents"), newBundle("old"))
	linkFolder(t, flat, filepath.Join(root, "to-flat"))
	cases := map[string]string{
		filepath.Join(flat, binaryName):                     flat,
		filepath.Join(app, "Contents", "MacOS", binaryName): app,
		filepath.Join(root, "to-flat", binaryName):          flat,
	}
	// Only macOS has bundles, and only a symbolic link leads into one there.
	if runtime.GOOS != "windows" {
		linkFolder(t, filepath.Join(app, "Contents", "MacOS"), filepath.Join(root, "to-bundle"))
		cases[filepath.Join(root, "to-bundle", binaryName)] = app
	}

	for exe, want := range cases {
		got, err := WritesIn(exe)
		if err != nil || !sameFolder(got, want) {
			t.Errorf("WritesIn(%s) = %q, %v; want %q", exe, got, err, want)
		}
	}
	if _, err := WritesIn(filepath.Join(root, "gone", binaryName)); err == nil {
		t.Error("WritesIn gave a folder for a program that is not there")
	}
}

// A program reached through a link to its folder (on Windows a junction,
// which Go cannot follow) is updated in the folder the link leads to.
func TestApplyThroughALinkedFolder(t *testing.T) {
	root := t.TempDir()
	install := filepath.Join(root, "install")
	writeTree(t, install, map[string]string{binaryName: "the old program"})
	linkFolder(t, install, filepath.Join(root, "linked"))
	dir := filepath.Join(root, "update")
	staged := filepath.Join(dir, "staging", binaryName)
	writeTree(t, filepath.Dir(staged), map[string]string{binaryName: "the new program"})
	if err := recordAt(dir, &Pending{Version: "v9.9.9", Binary: staged}); err != nil {
		t.Fatal(err)
	}

	if err := Apply(dir, filepath.Join(root, "linked", binaryName)); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(install, binaryName)); string(got) != "the new program" {
		t.Errorf("program = %q, want the new one", got)
	}
}
