package files

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// In a repository git finds the files a search reads; the hits are the ones
// reading every file finds, whatever the query, rule or file.
func TestSearchThroughGitFindsWhatReadingEveryFileFinds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	put(t, dir, "src/a.go", "func Run() {}\nrunner := f(x)\nrun_it()\nRUN\nparseHeaderError here\r\n")
	put(t, dir, "src/b.txt", "Needle, needle! NEEDLE\n")
	put(t, dir, "src/é.txt", "Café NEEDLE ÉTÉ été\n")
	put(t, dir, "big.txt", "needle\n"+strings.Repeat("x", proto.MaxFileSize))
	put(t, dir, "bin.dat", "needle\x00")
	put(t, dir, ".gitattributes", "attr.txt binary\n")
	put(t, dir, "attr.txt", "needle in a file git is told is binary\n")
	put(t, dir, ".gitignore", "ignored/\n")
	put(t, dir, "ignored/c.txt", "needle\n")
	put(t, dir, "web/app.ts", "const needle = run;\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "fixture")
	put(t, dir, "new/u.txt", "needle, untracked\n")
	put(t, dir, "src/b.txt", "Needle, needle! NEEDLE\nchanged since: needle\n")

	skipB := func(rel string) bool { return rel == "src/b.txt" }
	for _, c := range []struct {
		q    Query
		skip []func(string) bool
		git  bool // git finds the files
	}{
		{q: Query{Text: "needle"}, git: true},
		{q: Query{Text: "needle", CaseSensitive: true}, git: true},
		{q: Query{Text: "NEEDLE", WholeWord: true}, git: true},
		{q: Query{Text: "run", WholeWord: true}, git: true},
		{q: Query{Text: "needle", Mask: "*.ts"}, git: true},
		{q: Query{Text: "needle"}, skip: []func(string) bool{skipB}, git: true},
		{q: Query{Text: `parse\w+Error`, Regex: true}, git: true},
		{q: Query{Text: `(?i)RUN_it\(`, Regex: true, CaseSensitive: true}, git: true},
		{q: Query{Text: `ru?n`, Regex: true}}, // no text every match holds
		{q: Query{Text: "été"}},               // git folds ASCII alone
		{q: Query{Text: "été", CaseSensitive: true}, git: true},
	} {
		run := func(inRepo bool) []string {
			var out bytes.Buffer
			if err := searchIn(context.Background(), dir, c.q, &out, inRepo, c.skip...); err != nil {
				t.Fatalf("%+v: %v", c.q, err)
			}
			got := hits(t, out.Bytes())
			slices.Sort(got)
			return got
		}
		if _, _, ok := prefilter(c.q); ok != c.git {
			t.Errorf("%+v: git finds the files: %v", c.q, ok)
		}
		walked, viaGit := run(false), run(true)
		if len(walked) == 0 {
			t.Errorf("%+v: no hits to compare", c.q)
		}
		if !slices.Equal(walked, viaGit) {
			t.Errorf("%+v: reading every file found %v, through git %v", c.q, walked, viaGit)
		}
	}
}
