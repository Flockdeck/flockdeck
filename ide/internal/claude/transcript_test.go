package claude

import (
	"context"
	"os"
	"path/filepath"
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
