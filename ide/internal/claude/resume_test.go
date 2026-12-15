package claude

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestResumeAndEarlier(t *testing.T) {
	f := newFixture(t)
	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for id, body := range map[string]string{
		"aaaa":  `{"type":"user","message":{"content":"<command-name>x</command-name>"}}` + "\n" + `{"type":"user","message":{"content":"Add a retry button"}}`,
		"empty": `{"type":"mode"}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	list, err := f.Earlier("p")
	if err != nil || len(list.Conversations) != 1 || list.Conversations[0].Title != "Add a retry button" {
		t.Fatalf("%+v %v", list, err)
	}
	if _, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "none"}); err == nil {
		t.Error("resumed what is not stored")
	}
	s, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa"})
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "aaaa" || s.Name != "Add a retry button" || !slices.Equal(f.terms.started[0].spec.Argv[1:3], []string{"--resume", "aaaa"}) {
		t.Errorf("%+v %v", s, f.terms.started[0].spec.Argv)
	}
	if _, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa"}); err != nil || len(f.terms.started) != 1 {
		t.Errorf("resuming a running session started another: %v", err)
	}
	if list, _ := f.Earlier("p"); len(list.Conversations) != 0 {
		t.Errorf("an open conversation is listed as earlier: %+v", list)
	}
}

// Titles are kept between lists, and read again once the file changes: a
// title given later replaces the first thing asked.
func TestAnEarlierConversationsTitleFollowsItsFile(t *testing.T) {
	f := newFixture(t)
	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "bbbb.jsonl")
	write := func(body string) string {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		list, err := f.Earlier("p")
		if err != nil || len(list.Conversations) != 1 {
			t.Fatalf("%+v %v", list, err)
		}
		return list.Conversations[0].Title
	}
	asked := `{"type":"user","message":{"content":"Fix the login"}}` + "\n"
	if got := write(asked); got != "Fix the login" {
		t.Errorf("first title %q", got)
	}
	if got := write(asked + `{"type":"custom-title","customTitle":"Login fix"}` + "\n"); got != "Login fix" {
		t.Errorf("after a title was given: %q", got)
	}
}

// After /clear a session holds a new conversation under its old id. The one it
// cleared is listed as earlier and must still open.
func TestTheConversationBeforeAClearCanBeResumed(t *testing.T) {
	f := newFixture(t)
	s := f.start(t, proto.SessionStartParams{})
	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"type":"user","message":{"content":"Fix the build"}}`
	if err := os.WriteFile(filepath.Join(dir, s.ID+".jsonl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	after := newID()
	f.Apply(s.ID, f.get(t, s.ID).LaunchID, Event{Name: "SessionStart", Source: "clear", SessionID: after})
	list, err := f.Earlier("p")
	if err != nil || len(list.Conversations) != 1 || list.Conversations[0].ConversationID != s.ID {
		t.Fatalf("earlier %+v %v", list, err)
	}
	r, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: s.ID})
	if err != nil {
		t.Fatal(err)
	}
	if r.ID == s.ID || r.ConversationID != s.ID {
		t.Fatalf("resumed as %+v", r)
	}
	argv := f.terms.started[1].spec.Argv
	if i := slices.Index(argv, "--resume"); i < 0 || argv[i+1] != s.ID {
		t.Fatalf("argv %v", argv)
	}
	if _, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: s.ID}); err != nil || len(f.terms.started) != 2 {
		t.Fatalf("a second resume started another: %v", err)
	}
}

// A fork is a new session on a copy of the conversation, which may be open
// in another session; the copy takes the new session's id.
func TestAForkIsANewSessionOnACopy(t *testing.T) {
	f := newFixture(t)
	f.version.version = "2.1.341 (Claude Code)"
	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "aaaa.jsonl"), []byte(`{"type":"user","message":{"content":"Add a retry button"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	open, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa"})
	if err != nil {
		t.Fatal(err)
	}
	fork, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa", Fork: true})
	if err != nil {
		t.Fatal(err)
	}
	if fork.ID == open.ID || fork.ConversationID != fork.ID || fork.Name != "Fork of Add a retry button" || len(f.List()) != 2 {
		t.Fatalf("%+v", fork)
	}
	argv := f.terms.started[1].spec.Argv
	want := []string{"--resume", "aaaa", "--fork-session", "--session-id", fork.ID}
	if i := slices.Index(argv, "--resume"); i < 0 || !slices.Equal(argv[i:i+5], want) {
		t.Errorf("forked with %v", argv)
	}
	if _, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "none", Fork: true}); err == nil {
		t.Error("forked what is not stored")
	}
}

// Without --model a resumed conversation ran on Claude's default, not the
// model the project's sessions start with; a fork ran so too, even of a
// session open on another model.
func TestAResumedOrForkedConversationRunsOnTheProjectsModel(t *testing.T) {
	f := newFixture(t)
	f.version.version = "2.1.341 (Claude Code)"
	f.o.Projects = modelProject{oneProject{f.root}, "haiku"}
	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"aaaa", "bbbb"} {
		if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(`{"type":"user","message":{"content":"Add a retry button"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	flag := func(argv []string, name string) string {
		if i := slices.Index(argv, name); i >= 0 && i+1 < len(argv) {
			return argv[i+1]
		}
		return ""
	}
	open, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa"})
	if err != nil {
		t.Fatal(err)
	}
	if got := flag(f.terms.started[0].spec.Argv, "--model"); got != "haiku" || open.Model != "haiku" {
		t.Fatalf("resumed on %q, session says %q", got, open.Model)
	}
	f.mu.Lock()
	for _, s := range f.sessions {
		if s.ID == open.ID {
			s.Model, s.Effort = "sonnet", "high"
		}
	}
	f.mu.Unlock()
	fork, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa", Fork: true})
	if err != nil {
		t.Fatal(err)
	}
	argv := f.terms.started[1].spec.Argv
	if flag(argv, "--model") != "sonnet" || flag(argv, "--effort") != "high" || fork.Model != "sonnet" || fork.Effort != "high" {
		t.Fatalf("a fork of an open session ran with %v as %+v", argv, fork)
	}
	if _, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "bbbb", Fork: true}); err != nil {
		t.Fatal(err)
	}
	if got := flag(f.terms.started[2].spec.Argv, "--model"); got != "haiku" {
		t.Fatalf("a fork of a closed conversation ran on %q", got)
	}
}

// A fork restarted before its copy was stored started an empty conversation,
// and the context it was a fork of was gone.
func TestAForkRestartedBeforeItsCopyIsStoredIsForkedAgain(t *testing.T) {
	f := newFixture(t)
	f.version.version = "2.1.341 (Claude Code)"
	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(id string) {
		if err := os.WriteFile(filepath.Join(dir, id+".jsonl"), []byte(`{"type":"user","message":{"content":"Add a retry button"}}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("aaaa")
	fork, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa", Fork: true})
	if err != nil {
		t.Fatal(err)
	}
	if fork.ForkOf != "aaaa" {
		t.Fatalf("the fork does not say what it is of: %+v", fork)
	}
	tail := func(n int) []string {
		argv := f.terms.started[n].spec.Argv
		i := slices.Index(argv, "--resume")
		if i < 0 {
			return nil
		}
		return argv[i:min(len(argv), i+5)]
	}
	if _, err := f.Restart(context.Background(), fork.ID); err != nil {
		t.Fatal(err)
	}
	if got, want := tail(1), []string{"--resume", "aaaa", "--fork-session", "--session-id", fork.ID}; !slices.Equal(got, want) {
		t.Fatalf("restarted with %v, want %v", got, want)
	}
	write(fork.ID)
	if _, err := f.Restart(context.Background(), fork.ID); err != nil {
		t.Fatal(err)
	}
	if got := tail(2); len(got) < 2 || got[1] != fork.ID || slices.Contains(got, "--fork-session") {
		t.Fatalf("a stored copy was not resumed: %v", f.terms.started[2].spec.Argv)
	}
}

// A fork of a session in plan mode ran in the user's default mode.
func TestAForkRunsInTheModeItsSessionIsIn(t *testing.T) {
	f := newFixture(t)
	f.version.version = "2.1.341 (Claude Code)"
	name, _ := slug(f.root)
	dir := filepath.Join(f.claude, "projects", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "aaaa.jsonl"), []byte(`{"type":"user","message":{"content":"Plan it"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	mode := func(n int) string {
		argv := f.terms.started[n].spec.Argv
		if i := slices.Index(argv, "--permission-mode"); i >= 0 && i+1 < len(argv) {
			return argv[i+1]
		}
		return ""
	}
	// A closed conversation from Earlier keeps the project's default.
	_, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa", Fork: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := mode(0); got != "" {
		t.Fatalf("a fork of a closed conversation ran in %q", got)
	}
	open, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa"})
	if err != nil {
		t.Fatal(err)
	}
	e, err := parse([]byte(`{"hook_event_name":"UserPromptSubmit","permission_mode":"plan"}`))
	if err != nil {
		t.Fatal(err)
	}
	f.Apply(open.ID, f.get(t, open.ID).LaunchID, e)
	fork, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa", Fork: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := mode(2); got != "plan" {
		t.Fatalf("the fork ran in %q, not plan: %v", got, f.terms.started[2].spec.Argv)
	}
	if _, err := f.Restart(context.Background(), fork.ID); err != nil {
		t.Fatal(err)
	}
	if got := mode(3); got != "plan" {
		t.Fatalf("the restarted fork ran in %q", got)
	}
}

// A project reached through a symbolic link has its conversations where
// Claude Code keeps them, under the resolved folder's name, and those under
// the link's own name are found as well, each listed once.
func TestAProjectReachedThroughALinkResumesItsConversations(t *testing.T) {
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	f := newFixtureAt(t, link)
	for dir, ids := range map[string][]string{real: {"aaaa", "bbbb"}, link: {"bbbb", "cccc"}} {
		name, _ := slug(dir)
		folder := filepath.Join(f.claude, "projects", name)
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, id := range ids {
			body := `{"type":"user","message":{"content":"Talk ` + id + `"}}` + "\n"
			if err := os.WriteFile(filepath.Join(folder, id+".jsonl"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	list, err := f.Earlier("p")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, c := range list.Conversations {
		ids = append(ids, c.ConversationID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"aaaa", "bbbb", "cccc"}) {
		t.Errorf("listed %q", ids)
	}
	if _, err := f.Resume(context.Background(), proto.SessionResumeParams{ProjectID: "p", ConversationID: "aaaa"}); err != nil {
		t.Fatal(err)
	}
	if argv := f.terms.started[0].spec.Argv; !slices.Equal(argv[1:3], []string{"--resume", "aaaa"}) {
		t.Errorf("started with %q", argv)
	}
}
