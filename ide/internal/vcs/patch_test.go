package vcs

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/files"
	"github.com/jmwri/flockdeck/ide/proto"
)

// A patch made of some changes applies to a clean checkout and makes them
// again; checking it writes nothing.
func TestAPatchIsMadeAndApplied(t *testing.T) {
	work, _ := repos(t)
	write(t, work, "a.txt", "patched\n")
	write(t, work, "b.txt", "not in the patch\n")
	git(t, work, "add", "b.txt")
	p, err := Patch(ctx, work, []string{"a.txt"})
	if err != nil || !strings.Contains(p.Diff, "+patched") || strings.Contains(p.Diff, "b.txt") {
		t.Fatalf("%+v %v", p, err)
	}
	git(t, work, "checkout", "--", "a.txt")
	res, err := ApplyPatch(ctx, work, p.Diff, true)
	if err != nil || !slices.Equal(res.Files, []string{"a.txt"}) || read(t, work, "a.txt") != "one\n" {
		t.Fatalf("check: %+v %v", res, err)
	}
	if _, err := ApplyPatch(ctx, work, p.Diff, false); err != nil || read(t, work, "a.txt") != "patched\n" {
		t.Fatal("apply", err)
	}
	_, err = ApplyPatch(ctx, work, p.Diff, false)
	code(t, err, proto.CodeConflict)
}

func patchOf(path, body string) string {
	return "diff --git a/" + path + " b/" + path + "\nnew file mode 100644\n--- /dev/null\n+++ b/" + path + "\n@@ -0,0 +1 @@\n+" + body + "\n"
}

// Every patch the window cannot vouch for is refused before git writes:
// links and submodules in the patch, paths into git's folder, the state
// folder or out of the checkout, a link on disk on the way, and size.
func TestAPatchIsRefused(t *testing.T) {
	work, _ := repos(t)
	link := "diff --git a/l b/l\nnew file mode 120000\n--- /dev/null\n+++ b/l\n@@ -0,0 +1 @@\n+/etc/passwd\n\\ No newline at end of file\n"
	module := "diff --git a/m b/m\nnew file mode 160000\nindex 0000000..1111111\n--- /dev/null\n+++ b/m\n@@ -0,0 +1 @@\n+Subproject commit 1111111111111111111111111111111111111111\n"
	changed := "diff --git a/l b/l\nindex 1111111..2222222 120000\n--- a/l\n+++ b/l\n@@ -1 +1 @@\n-x\n+y\n"
	for name, patch := range map[string]string{
		"link": link, "submodule": module, "a changed link": changed,
		"a link spelled 0120000":        strings.Replace(link, "mode 120000", "mode 0120000", 1),
		"a link with two spaces":        strings.Replace(link, "mode 120000", "mode  120000", 1),
		"a submodule spelled 0160000":   strings.Replace(strings.Replace(module, "mode 160000", "mode 0160000", 1), "Subproject commit", "Subproject  commit", 1),
		"a file's mode made a link":     "diff --git a/a.txt b/a.txt\nold mode 100644\nnew mode 0120000\n",
		"a link's index line spelled 0": strings.Replace(changed, " 120000", " 0120000", 1),
		"into .git":                     patchOf(".git/hooks/pre-commit", "evil"),
		"into .GIT. ":                   patchOf(".GIT/config", "evil"),
		"empty":                         "  \n",
		"not a patch":                   "hello\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ApplyPatch(ctx, work, patch, false)
			code(t, err, proto.CodeInvalid)
		})
	}
	_, err := ApplyPatch(ctx, work, strings.Repeat("x", proto.MaxPatch+1), false)
	code(t, err, proto.CodeTooLarge)
	for _, made := range []string{".git/hooks/pre-commit", "l", "m"} {
		if _, err := os.Lstat(filepath.Join(work, made)); err == nil {
			t.Fatal("a refused patch wrote", made)
		}
	}

	files.Protect(filepath.Join(work, "state"))
	defer files.Protect(filepath.Join(work, "nothing"))
	if err := os.Mkdir(filepath.Join(work, "state"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = ApplyPatch(ctx, work, patchOf("state/x.json", "{}"), false)
	code(t, err, proto.CodeNotFound)
}

// A folder that is a link (a junction on Windows) is not followed.
func TestAPatchThroughALinkOnDiskIsRefused(t *testing.T) {
	work, _ := repos(t)
	outside := t.TempDir()
	at := filepath.Join(work, "sub")
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", at, outside).CombinedOutput(); err != nil {
			t.Skipf("mklink: %v %s", err, out)
		}
	} else if err := os.Symlink(outside, at); err != nil {
		t.Skip(err)
	}
	_, err := ApplyPatch(ctx, work, patchOf("sub/x.txt", "out"), false)
	code(t, err, proto.CodeInvalid)
	if _, err := os.Stat(filepath.Join(outside, "x.txt")); err == nil {
		t.Fatal("a patch wrote through a link")
	}
}

// Only the modes in git's summary count: a file named like a mode is not a link.
func TestLinkModesAreReadFromTheSummaryModesOnly(t *testing.T) {
	for summary, want := range map[string]bool{
		" create mode 120000 l\n":                true,
		" delete mode 160000 m\n":                true,
		" mode change 100644 => 120000 a.txt\n":  true,
		" mode change 120000 => 100644 a.txt\n":  true,
		" create mode 100644 120000\n":           false,
		" mode change 100644 => 100755 160000\n": false,
		" rename 120000 => b (100%)\n":           false,
	} {
		if linkOrModuleIn(summary) != want {
			t.Errorf("%q: want %v", summary, want)
		}
	}
}
