package gittest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/internal/gitx/gitxtest"
)

// MultiRepo is a project folder that holds repositories rather than being one:
// api and web, libs/shared one folder deeper, and notes.md outside them all.
// Each repository has one commit, ignores out/, and has an ignored
// out/build.log. A clone under node_modules and one in a hidden folder are
// there too, and are not the project's repositories.
//
// The folder is made once for each test binary, which takes about thirty runs
// of git, and copied for each test. A package that uses it calls
// RemoveTemplates from its TestMain.
func MultiRepo(t testing.TB) (root string) {
	t.Helper()
	return multiRepo.Copy(t)
}

// RemoveTemplates deletes the folders MultiRepo copies, once the package's
// tests have run.
func RemoveTemplates() { multiRepo.Remove() }

var multiRepo = gitxtest.NewTemplate(func(t testing.TB, root string) {
	put := func(rel, text string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	repo := func(rel string) {
		dir := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		Run(t, dir, "init", "-q", "--initial-branch=main")
		Run(t, dir, "config", "core.autocrlf", "false")
		Run(t, dir, "config", "user.name", "t")
		Run(t, dir, "config", "user.email", "t@example.com")
		put(rel+"/.gitignore", "out/\n")
		put(rel+"/README.md", "# "+rel+"\n")
		Run(t, dir, "add", "-A")
		Run(t, dir, "commit", "-q", "-m", "first")
		put(rel+"/out/build.log", "built\n")
	}
	for _, rel := range []string{"api", "web", "libs/shared", "node_modules/dep", ".cache/clone"} {
		repo(rel)
	}
	put("notes.md", "notes\n")
})
