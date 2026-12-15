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

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/gitx"
)

// conversations writes transcripts into the fixture's project folder, the
// first newest.
func (f *fixture) conversations(t *testing.T, bodies ...[2]string) {
	t.Helper()
	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for i, b := range bodies {
		p := filepath.Join(dir, b[0]+".jsonl")
		if err := os.WriteFile(p, []byte(b[1]), 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-time.Duration(i) * time.Hour)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

const retryTalk = `{"type":"user","message":{"content":"<command-name>/clear</command-name>"}}
{"type":"user","message":{"content":"Add a Retry button to the upload form"}}
{"type":"assistant","message":{"content":[{"type":"text","text":"I'll add the RETRY button.\nFirst I read the form."},{"type":"tool_use","name":"Read","input":{}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","content":"retry retry retry"}]}}
{"type":"user","isMeta":true,"message":{"content":"retry from the CLI"}}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{}}]}}
{"type":"assistant","message":{"content":[{"type":"text","text":"Done."}]}}
`

// A search finds what you and Claude said, case aside, newest first, with
// who said it; tool output, commands and the CLI's notes are not searched.
func TestSearchFindsWhatWasSaid(t *testing.T) {
	f := newFixture(t)
	long := `{"type":"assistant","message":{"content":"` + strings.Repeat("x", maxLine) + ` retry"}}` + "\n"
	f.conversations(t,
		[2]string{"bbbb", `{"type":"user","message":{"content":"Why does retry fail on Windows?"}}`},
		[2]string{"aaaa", retryTalk},
		[2]string{"cccc", `{"type":"user","message":{"content":"Rename the module"}}` + "\n" + long},
	)
	got, err := f.Search(context.Background(), "p", "retry")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Matches) != 2 || got.Matches[0].ConversationID != "bbbb" || got.Matches[1].ConversationID != "aaaa" || got.More {
		t.Fatalf("matches %+v", got)
	}
	want := []string{"You: Add a Retry button to the upload form", "Claude: I'll add the RETRY button. First I read the form."}
	if a := got.Matches[1]; a.Title != "Add a Retry button to the upload form" || strings.Join(a.Snippets, "|") != strings.Join(want, "|") {
		t.Errorf("snippets %q, title %q", a.Snippets, a.Title)
	}
	for _, q := range []string{"r", " ", "a\x1bb"} {
		if _, err := f.Search(context.Background(), "p", q); err == nil {
			t.Errorf("searched for %q", q)
		}
	}
}

// A conversation held by a session says which.
func TestSearchSaysWhichSessionHoldsAConversation(t *testing.T) {
	f := newFixture(t)
	f.conversations(t, [2]string{"aaaa", retryTalk})
	s, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa"})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.Search(context.Background(), "p", "upload form")
	if err != nil || len(got.Matches) != 1 || got.Matches[0].SessionID != s.ID {
		t.Fatalf("%+v %v", got, err)
	}
}

// A snippet keeps the match and some text either side.
func TestSnippetsAreCutAroundTheMatch(t *testing.T) {
	text := strings.Repeat("before ", 50) + "NEEDLE" + strings.Repeat(" after", 50)
	at := strings.Index(text, "NEEDLE")
	got := snippet(text, at, at+6)
	if !strings.HasPrefix(got, "...") || !strings.HasSuffix(got, "...") || !strings.Contains(got, "NEEDLE") || len([]rune(got)) > snippetRunes+8 {
		t.Errorf("snippet %q", got)
	}
}

// An export is what you and Claude said, in turns, with the tools Claude used,
// named after the conversation.
func TestATranscriptIsMarkdownOfTheTurns(t *testing.T) {
	f := newFixture(t)
	f.conversations(t, [2]string{"aaaa", retryTalk})
	name, text, err := f.Transcript("p", "aaaa")
	if err != nil {
		t.Fatal(err)
	}
	if name != "Add a Retry button to the upload form.md" {
		t.Errorf("name %q", name)
	}
	body := string(text)
	_, body, _ = strings.Cut(body, "\n\n") // the title
	_, body, _ = strings.Cut(body, "\n")   // the date
	want := "\n## You\n\nAdd a Retry button to the upload form\n\n## Claude\n\nI'll add the RETRY button.\nFirst I read the form.\n\n_Used Read._\n\n_Used Edit._\n\nDone.\n"
	if !strings.HasPrefix(string(text), "# Add a Retry button to the upload form\n\n") || body != want {
		t.Errorf("transcript\n%s", text)
	}
	if _, _, err := f.Transcript("p", "none"); err == nil {
		t.Error("exported a conversation that is not stored")
	}
}

// A search reads at most its budget of transcripts, and says there may be
// more when it stops at it.
func TestASearchStopsAtItsByteBudget(t *testing.T) {
	f := newFixture(t)
	newest := `{"type":"user","message":{"content":"Why does retry fail on Windows?"}}` + "\n"
	f.conversations(t, [2]string{"bbbb", newest}, [2]string{"aaaa", retryTalk})
	f.searchRead = int64(len(newest))
	got, err := f.Search(context.Background(), "p", "retry")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Matches) != 1 || got.Matches[0].ConversationID != "bbbb" || !got.More {
		t.Errorf("matches %+v", got)
	}
}

// An export reads at most its cap, even when what it reads is passed over,
// and refuses a conversation longer than that.
func TestAnExportStopsAtItsReadCap(t *testing.T) {
	f := newFixture(t)
	f.conversations(t, [2]string{"aaaa", retryTalk})
	f.exportRead = int64(len(retryTalk) / 2)
	_, _, err := f.Transcript("p", "aaaa")
	var e *proto.Error
	if !errors.As(err, &e) || e.Code != proto.CodeTooLarge {
		t.Errorf("Transcript = %v", err)
	}
}

// Only regular files are conversations: a folder named like one is passed
// over, and so is a link, unless it leads to a regular file.
func TestOnlyRegularFilesAreConversations(t *testing.T) {
	f := newFixture(t)
	f.conversations(t, [2]string{"aaaa", retryTalk})
	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(filepath.Join(dir, "dddd.jsonl"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "dddd.jsonl", "x"), []byte(retryTalk), 0o600); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(t.TempDir(), "kept.jsonl")
	if err := os.WriteFile(elsewhere, []byte(retryTalk), 0o600); err != nil {
		t.Fatal(err)
	}
	links := os.Symlink(elsewhere, filepath.Join(dir, "eeee.jsonl")) == nil &&
		os.Symlink(t.TempDir(), filepath.Join(dir, "ffff.jsonl")) == nil
	got, err := f.Search(context.Background(), "p", "retry")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range got.Matches {
		ids = append(ids, m.ConversationID)
	}
	want := []string{"aaaa"}
	if links {
		want = []string{"aaaa", "eeee"}
	}
	slices.Sort(ids)
	if !slices.Equal(ids, want) {
		t.Errorf("searched %v, want %v", ids, want)
	}
	for _, id := range []string{"dddd", "ffff"} {
		if _, _, err := f.Transcript("p", id); err == nil {
			t.Errorf("exported %s", id)
		}
	}
	if !links {
		t.Skip("links cannot be made here")
	}
}

// A conversation read in the app comes a page at a time, each page going on
// from where the last one stopped, with its title and when it was written.
func TestTurnsComeInPages(t *testing.T) {
	f := newFixture(t)
	f.conversations(t, [2]string{"aaaa", retryTalk})
	f.pageTurns = 2
	first, err := f.Turns("p", "aaaa", 0)
	if err != nil {
		t.Fatal(err)
	}
	if first.Title != "Add a Retry button to the upload form" || first.UpdatedAt == "" || first.Next == 0 {
		t.Fatalf("first page %+v", first)
	}
	want := []proto.Turn{
		{Text: "Add a Retry button to the upload form"},
		{Claude: true, Text: "I'll add the RETRY button.\nFirst I read the form.", Tools: []string{"Read"}},
	}
	if !slices.EqualFunc(first.Turns, want, sameTurn) {
		t.Errorf("first turns %+v", first.Turns)
	}
	second, err := f.Turns("p", "aaaa", first.Next)
	if err != nil {
		t.Fatal(err)
	}
	want = []proto.Turn{{Claude: true, Tools: []string{"Edit"}}, {Claude: true, Text: "Done."}}
	if !slices.EqualFunc(second.Turns, want, sameTurn) || second.Next != 0 {
		t.Errorf("second page %+v", second)
	}
}

func sameTurn(a, b proto.Turn) bool {
	return a.Claude == b.Claude && a.Text == b.Text && slices.Equal(a.Tools, b.Tools)
}

// A page is asked for only from the start of a line of the conversation, and
// only of a conversation that is stored.
func TestTurnsRefuseAPlaceThatIsNotOne(t *testing.T) {
	f := newFixture(t)
	f.conversations(t, [2]string{"aaaa", retryTalk})
	for _, at := range []int64{-1, 5, int64(len(retryTalk)) + 1} {
		if _, err := f.Turns("p", "aaaa", at); err == nil {
			t.Errorf("read a page from %d", at)
		}
	}
	if _, err := f.Turns("p", "none", 0); err == nil {
		t.Error("read a conversation that is not stored")
	}
}

// A page stops at its read budget, as in a long stretch of tool output, and
// the next page goes on from the last whole line it read.
func TestTurnsStopAtTheirReadBudget(t *testing.T) {
	f := newFixture(t)
	one := `{"type":"user","message":{"content":"first"}}` + "\n"
	output := `{"type":"user","message":{"content":[{"type":"tool_result","content":"` + strings.Repeat("x", 100) + `"}]}}` + "\n"
	three := `{"type":"assistant","message":{"content":"second"}}` + "\n"
	f.conversations(t, [2]string{"aaaa", one + output + three})
	f.pageRead = int64(len(one) + len(output) + 5)
	first, err := f.Turns("p", "aaaa", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Turns) != 1 || first.Turns[0].Text != "first" || first.Next != int64(len(one)+len(output)) {
		t.Fatalf("first page %+v", first)
	}
	second, err := f.Turns("p", "aaaa", first.Next)
	if err != nil || len(second.Turns) != 1 || second.Turns[0].Text != "second" || second.Next != 0 {
		t.Errorf("second page %+v %v", second, err)
	}
}

// A read budget that ends a message's line just before its newline leaves the
// message to the next page, which starts at its line: each message is read
// once, and every page can be read.
func TestTurnsCutJustBeforeANewlineGoOnFromThatLine(t *testing.T) {
	f := newFixture(t)
	one := `{"type":"user","message":{"content":"first"}}` + "\n"
	two := `{"type":"assistant","message":{"content":"second"}}` + "\n"
	three := `{"type":"user","message":{"content":"third"}}` + "\n"
	f.conversations(t, [2]string{"aaaa", one + two + three})
	f.pageRead = int64(len(one) + len(two) - 1)
	var got []string
	at := int64(0)
	for range 5 {
		page, err := f.Turns("p", "aaaa", at)
		if err != nil {
			t.Fatalf("the page from %d: %v", at, err)
		}
		for _, turn := range page.Turns {
			got = append(got, turn.Text)
		}
		if at = page.Next; at == 0 {
			break
		}
	}
	if want := []string{"first", "second", "third"}; !slices.Equal(got, want) {
		t.Errorf("read %q, want %q", got, want)
	}
}

// Listing a project's conversations runs git for its worktrees. A long
// conversation is read a page at a time, and each page listed them again.
func TestAConversationsPagesFindItWithoutListingAgain(t *testing.T) {
	f := newFixture(t)
	lines := strings.Repeat(`{"type":"user","message":{"content":"Add a Retry button"}}`+"\n", 5)
	f.conversations(t, [2]string{"aaaa", lines})
	f.pageTurns = 2
	listed := 0
	real := listWorktrees
	listWorktrees = func(dir string) ([]gitx.Worktree, error) { listed++; return real(dir) }
	t.Cleanup(func() { listWorktrees = real })
	page, err := f.Turns("p", "aaaa", 0)
	for err == nil && page.Next != 0 {
		page, err = f.Turns("p", "aaaa", page.Next)
	}
	if err != nil || listed != 1 {
		t.Fatalf("listed %d times, %v", listed, err)
	}
	// A conversation whose file has gone is looked for again, and is not there.
	name, _ := slug(f.root)
	if err := os.Remove(filepath.Join(f.claude, "projects", name, "aaaa.jsonl")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Turns("p", "aaaa", 0); err == nil || listed != 2 {
		t.Fatalf("a removed conversation: listed %d times, %v", listed, err)
	}
}

// Lines are checked for the query before they are parsed. What the check
// cannot see in the bytes is still found: a word whose K is the Kelvin sign,
// which case folding matches, as it is or escaped, and a query that JSON
// writes escaped.
func TestSearchFindsWhatTheLineCheckCannotSee(t *testing.T) {
	f := newFixture(t)
	f.conversations(t,
		[2]string{"aaaa", `{"type":"user","message":{"content":"Read it in \u212aelvin"}}` + "\n" + `{"type":"user","message":{"content":"Or in Kelvin"}}`},
		[2]string{"bbbb", `{"type":"user","message":{"content":"Rename the \"quoted\" field"}}`},
		[2]string{"cccc", `{"type":"user","message":{"content":"Retry the café upload"}}`},
	)
	for q, want := range map[string]string{"kelvin": "aaaa", `"quoted"`: "bbbb", "CAFÉ": "cccc", "retry": "cccc"} {
		got, err := f.Search(context.Background(), "p", q)
		if err != nil || len(got.Matches) != 1 || got.Matches[0].ConversationID != want {
			t.Errorf("%q: %+v, %v", q, got.Matches, err)
			continue
		}
		if q == "kelvin" && len(got.Matches[0].Snippets) != 2 {
			t.Errorf("kelvin, as it is and escaped: %q", got.Matches[0].Snippets)
		}
	}
}
