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
