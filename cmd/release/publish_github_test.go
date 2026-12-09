package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fakeGH stands in for gh in the test of .github/scripts/publish-github.sh. It
// logs what it was asked to change and keeps which tag is latest in a file.
const fakeGH = `#!/bin/sh
case "$1 $2" in
"api --paginate") printf '%s\n' $RELEASED ;;
"api -X") echo "$*" >>"$LOG"; case "$*" in *make_latest=true*) cp "$LOG.tag" "$LOG.latest" ;; esac ;;
"release view")
	case "$*" in
	*databaseId*) echo 7 ;;
	"release view --json"*) cat "$LOG.latest" ;;
	*) echo 'release not found' >&2; exit 1 ;;
	esac ;;
"release create") echo "$*" >>"$LOG"; echo "$3" >"$LOG.tag" ;;
*) exit 2 ;;
esac
`

// Which tags become GitHub's latest release: a plain one with no higher plain
// version published, and never a candidate.
func TestPublishGitHubLatest(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	for _, c := range []struct {
		tag, released string
		latest, pre   bool
	}{
		{"v1.0.0", "v0.9.4 ide-v9.0.0", true, false},
		{"v1.10.0", "v1.9.0", true, false},
		{"v1.0.1", "v1.1.0 v1.0.0", false, false},
		{"v1.0.0-rc.1", "v0.9.4", false, true},
	} {
		dir := t.TempDir()
		log := filepath.Join(dir, "log")
		dist := filepath.Join(dir, "dist")
		for name, data := range map[string]string{
			"gh": fakeGH, "log.latest": "v0.9.4\n", "notes": "n",
			"dist/latest.json": "{}", "dist/checksums.txt": "x",
		} {
			path := filepath.Join(dir, name)
			os.MkdirAll(filepath.Dir(path), 0o755)
			if err := os.WriteFile(path, []byte(data), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("sh", filepath.Join("..", "..", ".github", "scripts", "publish-github.sh"), c.tag, dist, filepath.Join(dir, "notes"))
		cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"),
			"GITHUB_REPOSITORY=o/r", "LOG="+log, "RELEASED="+c.released)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", c.tag, err, out)
		}
		got, err := os.ReadFile(log)
		if err != nil {
			t.Fatal(err)
		}
		want := "--latest=false"
		if c.latest {
			want = "--latest=true"
		}
		s := string(got)
		if !strings.Contains(s, want) || strings.Contains(s, "--prerelease") != c.pre || strings.Contains(s, "latest.json") {
			t.Errorf("%s with %s released: gh was asked\n%s", c.tag, c.released, s)
		}
	}
}
