package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A release's desktop window is built with the production tag, which leaves
// the webview's developer tools out; the host is built without tags.
func TestTheReleaseWindowIsBuiltWithoutDeveloperTools(t *testing.T) {
	app := buildArgs(".", "out", "-s", releaseTags)
	if i := slices.Index(app, "-tags"); i < 0 || app[i+1] != "production" {
		t.Errorf("the window is built with %q", app)
	}
	if host := buildArgs("./ide/cmd/flockdeck", "out", "-s", ""); slices.Contains(host, "-tags") {
		t.Errorf("the host is built with %q", host)
	}
	report := "app: go1.25\n\tpath\tflockdeck-app\n\tbuild\t-trimpath=true\n\tbuild\t-tags=production\n"
	if tagsOf(report) != "production" {
		t.Error("a production build was refused")
	}
	if tagsOf("app: go1.25\n\tbuild\t-trimpath=true\n") != "" || tagsOf("\tbuild\t-tags=production,devtools\n") != "production,devtools" {
		t.Error("the tags of a build were misread")
	}
}

// A test builds the host with shortwaits, which shortens the host's own
// waits. pack checks the tags of the programs it built, so a release cannot
// carry it; and no build but a test's names it.
func TestOnlyTestsBuildTheHostWithShortWaits(t *testing.T) {
	report := "flockdeck: go1.27\n\tbuild\t-tags=shortwaits\n"
	if tagsOf(report) == "" {
		t.Error("a host built with shortwaits reads as built without tags")
	}
	root := filepath.Join("..", "..", "..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))
		if d.IsDir() {
			if slices.Contains([]string{".git", "node_modules", "dist", ".test-out"}, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(rel, "_test.go") || strings.HasPrefix(rel, "ide/internal/hostwait/") || strings.HasPrefix(rel, "internal/testiso/") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), "shortwaits") {
			t.Errorf("%s names shortwaits, which only a test's build of the host may have", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
