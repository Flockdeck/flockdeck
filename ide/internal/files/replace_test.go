package files

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api/apitest"
	"github.com/jmwri/flockdeck/ide/proto"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for p, text := range files {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func onDisk(t *testing.T, dir, p string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, p))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func preview(t *testing.T, dir string, r Replacement) proto.ReplacePreview {
	t.Helper()
	got, err := PreviewReplace(context.Background(), dir, r)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// pickAll picks every match of every file a preview listed.
func pickAll(p proto.ReplacePreview) []proto.ReplacePick {
	var out []proto.ReplacePick
	for _, f := range p.Files {
		pick := proto.ReplacePick{Path: f.Path, Version: f.Version}
		for i := range f.Matches {
			pick.Matches = append(pick.Matches, i)
		}
		out = append(out, pick)
	}
	return out
}

func TestPreviewListsEveryMatchAndWhatItBecomes(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.go": "x := oldName(oldName)\r\nkeep\r\n\toldName()\n", "b.txt": "nothing here\n", "c.bin": "oldName\x00"})
	got := preview(t, dir, Replacement{Query: Query{Text: "oldName", CaseSensitive: true}, With: "newName"})
	if len(got.Files) != 1 || got.Files[0].Path != "a.go" || got.Truncated {
		t.Fatalf("files %+v", got.Files)
	}
	var lines []string
	for _, m := range got.Files[0].Matches {
		lines = append(lines, strings.Join([]string{m.Before, "[" + m.Text + "→" + m.With + "]", m.After}, ""))
	}
	want := []string{"x := [oldName→newName](oldName)", "x := oldName([oldName→newName])", "\t[oldName→newName]()"}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("matches:\n%s", strings.Join(lines, "\n"))
	}
	if m := got.Files[0].Matches[2]; m.Line != 3 || m.Col != 2 {
		t.Fatalf("third match at %d:%d", m.Line, m.Col)
	}
}

func TestReplaceChangesOnlyThePickedMatchesAndKeepsLineEndings(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.go": "a a\r\nb a\r\na", "b.go": "a\n"})
	r := Replacement{Query: Query{Text: "a", CaseSensitive: true, WholeWord: true}, With: "z"}
	p := preview(t, dir, r)
	picks := pickAll(p)
	picks[0].Matches = []int{1, 3, 1} // the second and the fourth, once each
	res, err := Replace(context.Background(), dir, r, picks)
	if err != nil {
		t.Fatal(err)
	}
	if got := onDisk(t, dir, "a.go"); got != "a z\r\nb a\r\nz" {
		t.Fatalf("a.go is %q", got)
	}
	if got := onDisk(t, dir, "b.go"); got != "z\n" {
		t.Fatalf("b.go is %q", got)
	}
	if len(res.Refused) != 0 || len(res.Replaced) != 2 || res.Replaced[0] != (proto.ReplacedFile{Path: "a.go", Count: 2}) {
		t.Fatalf("result %+v", res)
	}
}

func TestRegexGroupsAreFilledIn(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.go": "get(user, 1)\nget(team, 22)\n"})
	r := Replacement{Query: Query{Text: `get\((\w+), (?P<n>\d+)\)`, CaseSensitive: true, Regex: true}, With: "$1x[${n}] costs $$1"}
	if got := preview(t, dir, r).Files[0].Matches[1].With; got != "teamx[22] costs $1" {
		t.Fatalf("the preview says %q", got)
	}
	if _, err := Replace(context.Background(), dir, r, pickAll(preview(t, dir, r))); err != nil {
		t.Fatal(err)
	}
	if got := onDisk(t, dir, "a.go"); got != "userx[1] costs $1\nteamx[22] costs $1\n" {
		t.Fatalf("a.go is %q", got)
	}
	// Without Regex, the replacement is the text as typed.
	plain := Replacement{Query: Query{Text: "costs", CaseSensitive: true}, With: "$1"}
	if got := preview(t, dir, plain).Files[0].Matches[0].With; got != "$1" {
		t.Fatalf("plain text became %q", got)
	}
}

// A regex that matches nothing at some places, such as each word's edge,
// finds empty matches there before a real one. A match the preview found is
// still found when it is replaced.
func TestAMatchAfterEmptyMatchesIsReplaced(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.txt": "a,b,c,d,x\n"})
	r := Replacement{Query: Query{Text: `\bx*`, CaseSensitive: true, Regex: true}, With: "y"}
	p := preview(t, dir, r)
	if len(p.Files) != 1 || len(p.Files[0].Matches) != 1 || p.Files[0].Matches[0].Col != 9 {
		t.Fatalf("preview %+v", p.Files)
	}
	res, err := Replace(context.Background(), dir, r, pickAll(p))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Refused) != 0 {
		t.Fatalf("refused %+v", res.Refused)
	}
	if got := onDisk(t, dir, "a.txt"); got != "a,b,c,d,y\n" {
		t.Fatalf("a.txt is %q", got)
	}
}

// A file changed between the preview and the replace is left as it is, and
// said; the other files are still replaced.
func TestAFileChangedSinceThePreviewIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.go": "old\n", "b.go": "old\n"})
	r := Replacement{Query: Query{Text: "old"}, With: "new"}
	picks := pickAll(preview(t, dir, r))
	writeFiles(t, dir, map[string]string{"a.go": "old, and edited\n"})
	res, err := Replace(context.Background(), dir, r, picks)
	if err != nil {
		t.Fatal(err)
	}
	if got := onDisk(t, dir, "a.go"); got != "old, and edited\n" {
		t.Fatalf("a.go is %q", got)
	}
	if onDisk(t, dir, "b.go") != "new\n" {
		t.Fatal("b.go was not replaced")
	}
	if len(res.Refused) != 1 || res.Refused[0] != (proto.RefusedFile{Path: "a.go", Reason: "it changed since the preview"}) {
		t.Fatalf("refused %+v", res.Refused)
	}
}

func TestPicksAndReplacementsThatCannotBeMadeAreRefused(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.go": "old\n"})
	r := Replacement{Query: Query{Text: "old"}, With: "new"}
	picks := pickAll(preview(t, dir, r))
	for _, bad := range [][]int{{1}, {-1}, nil} {
		picks[0].Matches = bad
		res, err := Replace(context.Background(), dir, r, picks)
		if err != nil || len(res.Refused) != 1 {
			t.Fatalf("picks %v: %+v %v", bad, res, err)
		}
	}
	if onDisk(t, dir, "a.go") != "old\n" {
		t.Fatal("a refused pick changed the file")
	}
	if _, err := PreviewReplace(context.Background(), dir, Replacement{Query: Query{Text: "old"}, With: "two\nlines"}); err == nil {
		t.Fatal("a replacement of two lines was previewed")
	}
}

func TestAPreviewStopsAtTheLimit(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.go": strings.Repeat("x ", proto.MaxReplaceMatches+5)})
	got := preview(t, dir, Replacement{Query: Query{Text: "x"}, With: "y"})
	if !got.Truncated || len(got.Files[0].Matches) != proto.MaxReplaceMatches {
		t.Fatalf("truncated %v, %d matches", got.Truncated, len(got.Files[0].Matches))
	}
}

// allocated is how many bytes f allocates.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// A replacement that would make a file larger than any file the editor
// saves is refused before it is built: one group repeated in the
// replacement, on a long line, would otherwise take gigabytes.
func TestAReplacementTooLargeToSaveIsNotBuilt(t *testing.T) {
	dir := t.TempDir()
	line := strings.Repeat("x", 1<<20)
	writeFiles(t, dir, map[string]string{"a.txt": line + "\n"})
	r := Replacement{Query: Query{Text: `(.+)`, CaseSensitive: true, Regex: true}, With: strings.Repeat("$1", 100)}
	var err error
	if n := allocated(func() { _, err = PreviewReplace(context.Background(), dir, r) }); n > 32<<20 {
		t.Errorf("the preview allocated %d MB", n>>20)
	}
	if err == nil {
		t.Error("a replacement of 100 MB was previewed")
	}
	pick := []proto.ReplacePick{{Path: "a.txt", Version: Version([]byte(line + "\n")), Matches: []int{0}}}
	var res proto.ReplaceResult
	if n := allocated(func() { res, err = Replace(context.Background(), dir, r, pick) }); n > 32<<20 {
		t.Errorf("the replace allocated %d MB", n>>20)
	}
	if err != nil || len(res.Refused) != 1 {
		t.Errorf("replace: %+v %v", res, err)
	}
	// Many small replacements add up the same way. What is found grows with
	// the picks, which a request bounds, and not with the matches in the file.
	plain := Replacement{Query: Query{Text: "x", CaseSensitive: true}, With: strings.Repeat("y", 100)}
	pick[0].Matches = make([]int, 100_000)
	for i := range pick[0].Matches {
		pick[0].Matches[i] = i
	}
	if n := allocated(func() { res, err = Replace(context.Background(), dir, plain, pick) }); n > 96<<20 {
		t.Errorf("100,000 replacements allocated %d MB", n>>20)
	}
	if err != nil || len(res.Refused) != 1 || onDisk(t, dir, "a.txt") != line+"\n" {
		t.Errorf("replace: %+v %v", res, err)
	}
}

// A replace stops when its request is cancelled: the files not yet reached
// are left as they were.
func TestACancelledReplaceStopsBetweenFiles(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"a.go": "old\n", "b.go": "old\n"})
	r := Replacement{Query: Query{Text: "old"}, With: "new"}
	picks := pickAll(preview(t, dir, r))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Replace(ctx, dir, r, picks); err == nil {
		t.Error("a cancelled replace said it finished")
	}
	if onDisk(t, dir, "a.go") != "old\n" || onDisk(t, dir, "b.go") != "old\n" {
		t.Error("a cancelled replace changed a file")
	}
}

// Local history keeps each file a replace changes, before and after, as a
// save does: a file never opened, or untracked, has no other way back. The
// result names both versions, which the window restores to undo it.
func TestHistoryKeepsEachFileAReplaceChanges(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{"a.txt": "old a\n", "b.txt": "old b\n", "c.txt": "none\n"})
	h := &fakeHistory{read: make(chan struct{})}
	srv, checkout := served(t, root, h)
	q := proto.ReplacePreviewParams{SearchParams: proto.SearchParams{CheckoutParams: checkout, Query: "old", CaseSensitive: true}, Replacement: "new"}
	picks := pickAll(preview(t, root, ReplacementOf(q)))
	c := apitest.Connect(t, srv, context.Background(), proto.RoleOwner)
	var res proto.ReplaceResult
	if e := c.Call("files.replace", proto.ReplaceParams{ReplacePreviewParams: q, Files: picks}, &res); e != nil {
		t.Fatal(e)
	}
	for _, f := range res.Replaced {
		if f.Before != "1" || f.After != "2" {
			t.Errorf("%s was replaced between versions %q and %q, want 1 and 2", f.Path, f.Before, f.After)
		}
	}
	you := proto.HistoryAuthor{Kind: proto.AuthorYou}
	want := []historyCall{{"a.txt", proto.HistoryAuthor{}}, {"b.txt", proto.HistoryAuthor{}}, {"a.txt", you}, {"b.txt", you}}
	h.mu.Lock()
	defer h.mu.Unlock()
	if !slices.Equal(h.records, want) {
		t.Errorf("a replace kept %v, want %v", h.records, want)
	}
}
