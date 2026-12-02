package server

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/internal/ghcli"
	"github.com/jmwri/flockdeck/internal/gitx"
	"github.com/jmwri/flockdeck/internal/remote"
	"github.com/jmwri/flockdeck/internal/store"
)

// freshFake is the relay side with fresh lookups that a test can make fail, or
// answer with another usual key.
type freshFake struct {
	*approvalsFake
	down  atomic.Bool
	usual atomic.Pointer[[]byte]
}

func (f *freshFake) E2EDeviceKeyFresh(ctx context.Context, device string, o remote.KeyOrigin) ([]byte, bool) {
	if f.down.Load() {
		return nil, false
	}
	if p := f.usual.Load(); p != nil && o == remote.KeyOriginUsual {
		return *p, true
	}
	return f.E2EDeviceKey(ctx, device, o)
}

func (f *freshFake) E2EPublicKey() string { return hostKeyed{f.approvalsFake}.E2EPublicKey() }

// actEnv is a server with a repository, where "full" has Control agents.
func actEnv(t *testing.T) (*sealedEnv, *freshFake, string) {
	t.Helper()
	srv, _, repo := newRepoServer(t)
	srv.ptyRecheck = time.Hour
	e := newSealedEnvFor(t, srv)
	f := &freshFake{approvalsFake: e.fake}
	srv.SetRemote(f)
	e.grantControl(t, "full")
	return e, f, repo
}

func (w *ctlWindow) challenge() string {
	w.t.Helper()
	w.send(command{Cmd: "actChallenge", Req: "ch"})
	m := w.readType("actChallenge")
	n, _ := m["challenge"].(string)
	if len(n) != 32 || m["req"] != "ch" || m["expiresMs"] != float64(actChallengeLife/time.Millisecond) {
		w.t.Fatalf("actChallenge = %v", m)
	}
	return n
}

// refusedWith waits for the notice with exactly that text.
func (w *ctlWindow) refusedWith(text string) {
	w.t.Helper()
	for {
		if m := w.readType("notice"); m["text"] == text {
			return
		}
	}
}

func (w *ctlWindow) noticeWith(part string) {
	w.t.Helper()
	for {
		if m := w.readType("notice"); strings.Contains(m["text"].(string), part) {
			return
		}
	}
}

// liftedProbes is one of each lifted command, harmless if it runs.
func liftedProbes(repo string) []command {
	return []command{
		{Cmd: "startAgent", Root: repo},
		{Cmd: "commit", Path: repo, Text: "probe"},
		{Cmd: "gitPush", Path: repo},
		{Cmd: "gitPull", Path: repo},
		{Cmd: "ghPRComment", Path: repo, GHNumber: 1, GHBody: "probe"},
		{Cmd: "ghIssueComment", Path: repo, GHNumber: 1, GHBody: "probe"},
	}
}

// stubComments counts the comments that would have been posted.
func stubComments(t *testing.T) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	wasP, wasI := ghCommentPR, ghCommentIssue
	t.Cleanup(func() { ghCommentPR, ghCommentIssue = wasP, wasI })
	ghCommentPR = func(string, int, string) (*ghcli.Comment, error) { n.Add(1); return &ghcli.Comment{}, nil }
	ghCommentIssue = func(string, int, string) (*ghcli.Comment, error) { n.Add(1); return &ghcli.Comment{}, nil }
	return &n
}

func TestControlE2ERunsWhatItLifts(t *testing.T) {
	e, _, repo := actEnv(t)
	posted := stubComments(t)
	w, _ := e.ctlOpen(t, "full")

	// startAgent gets as far as its own check of the task.
	w.send(command{Cmd: "startAgent", Root: repo, Challenge: w.challenge()})
	w.noticeWith("A task is required")

	before := commitCount(t, repo)
	dirty(t, repo)
	w.send(command{Cmd: "commit", Path: repo, Text: "from the window", Challenge: w.challenge()})
	w.noticeWith("Committed in")
	if after := commitCount(t, repo); after == before {
		t.Error("nothing was committed")
	}

	// No remote: git says so itself, which shows the command reached it.
	for _, name := range []string{"gitPush", "gitPull"} {
		w.send(command{Cmd: name, Path: repo, Challenge: w.challenge()})
		m := w.readType("notice")
		for _, refusal := range []string{e2eNotAllowed, e2eStale, gitDeskOnly} {
			if m["text"] == refusal {
				t.Errorf("%s: %v", name, m["text"])
			}
		}
	}

	for _, name := range []string{"ghPRComment", "ghIssueComment"} {
		w.send(command{Cmd: name, Path: repo, GHNumber: 1, GHBody: "hello", Challenge: w.challenge()})
	}
	sealedWaitFor(t, "both comments", func() bool { return posted.Load() == 2 })
}

// Each condition on its own is enough to refuse every lifted command.
func TestControlE2ERefusesWithAConditionMissing(t *testing.T) {
	for name, tc := range map[string]struct {
		take func(t *testing.T, e *sealedEnv, f *freshFake)
		want string
	}{
		"control off": {func(t *testing.T, e *sealedEnv, _ *freshFake) {
			e.setControl(t, "full", store.RoleFull, false, "")
		}, e2eNotAllowed},
		"control for another key": {func(t *testing.T, e *sealedEnv, _ *freshFake) {
			e.setControl(t, "full", store.RoleFull, true, store.KeyHash([]byte("another")))
		}, e2eNotAllowed},
		"relay cannot say": {func(_ *testing.T, _ *sealedEnv, f *freshFake) { f.down.Store(true) }, e2eNotAllowed},
		"usual key changed": {func(t *testing.T, e *sealedEnv, f *freshFake) {
			k := e.devs["fresh"].priv.PublicKey().Bytes()
			f.usual.Store(&k)
		}, e2eNotAllowed},
		"usual key not verified": {func(t *testing.T, e *sealedEnv, f *freshFake) {
			// Control granted for a usual key the desk has not verified.
			k := e.devs["fresh"].priv.PublicKey().Bytes()
			f.usual.Store(&k)
			e.setControl(t, "full", store.RoleFull, true, store.KeyHash(k))
		}, e2eNotAllowed},
	} {
		t.Run(name, func(t *testing.T) {
			e, f, repo := actEnv(t)
			posted := stubComments(t)
			before := commitCount(t, repo)
			dirty(t, repo)
			w, _ := e.ctlOpen(t, "full")
			tc.take(t, e, f)
			for _, cmd := range liftedProbes(repo) {
				cmd.Challenge = w.challenge()
				w.send(cmd)
				w.refusedWith(tc.want)
			}
			if posted.Load() != 0 || commitCount(t, repo) != before {
				t.Error("something ran")
			}
		})
	}
}

func TestControlE2EWantsAFreshChallenge(t *testing.T) {
	e, _, repo := actEnv(t)
	posted := stubComments(t)
	w, _ := e.ctlOpen(t, "full")
	other, _ := e.ctlOpen(t, "full")

	comment := func(ch string) command {
		return command{Cmd: "ghPRComment", Path: repo, GHNumber: 1, GHBody: "x", Challenge: ch}
	}
	for _, ch := range []string{"", "guess", other.challenge()} {
		w.send(comment(ch))
		w.refusedWith(e2eStale)
	}

	// Used once, and not again.
	ch := w.challenge()
	w.send(comment(ch))
	sealedWaitFor(t, "the comment", func() bool { return posted.Load() == 1 })
	w.send(comment(ch))
	w.refusedWith(e2eStale)

	// Held back past its life.
	ch = w.challenge()
	var link *controlE2E
	e.srv.mu.Lock()
	for c := range e.srv.clients {
		if c.enc == nil {
			continue
		}
		c.enc.mu.Lock()
		if _, ok := c.enc.challenges[ch]; ok {
			link = c.enc
		}
		c.enc.mu.Unlock()
	}
	e.srv.mu.Unlock()
	if link == nil {
		t.Fatal("no socket holds the challenge")
	}
	link.mu.Lock()
	link.challenges[ch] = time.Now().Add(-time.Millisecond)
	link.mu.Unlock()
	w.send(comment(ch))
	w.refusedWith(e2eStale)

	// Only so many wait at once.
	for range actChallengesMax {
		w.challenge()
	}
	w.send(command{Cmd: "actChallenge"})
	w.noticeWith("Too many requests are waiting")
	if posted.Load() != 1 {
		t.Errorf("%d comments posted", posted.Load())
	}
}

// The plain socket, whatever headers the relay writes on it and whatever it
// sends as a challenge, runs none of them.
func TestPlainControlSocketLiftsNothing(t *testing.T) {
	e, _, repo := actEnv(t)
	posted := stubComments(t)
	before := commitCount(t, repo)
	dirty(t, repo)
	w, _ := e.ctlOpen(t, "full")
	stolen := w.challenge()

	conn := e.ctlDial(t, "/ws/control", e.ctlHeader("full"))
	for _, cmd := range append(liftedProbes(repo), command{Cmd: "actChallenge"}) {
		cmd.Challenge = stolen
		data, _ := json.Marshal(cmd)
		if err := ctlWrite(conn, websocket.MessageText, data); err != nil {
			t.Fatal(err)
		}
		n := nextOfType(t, conn, "notice")
		if n["error"] != true {
			t.Errorf("%s: %v", cmd.Cmd, n)
		}
	}
	if posted.Load() != 0 || commitCount(t, repo) != before {
		t.Error("something ran")
	}

	// The functions themselves are keyed on enc, not on deskOrigin or page.
	forged := &controlClient{remote: true, deskOrigin: true, page: true, device: "full", out: make(chan []byte, 8), ready: make(chan struct{}, 1)}
	for _, cmd := range liftedProbes(repo)[1:] {
		if !e.srv.gitAskedOfDesk(forged, cmd) && cmd.Cmd != "startAgent" {
			t.Errorf("%s is let through for a window without enc", cmd.Cmd)
		}
	}
	empty := &controlClient{remote: true, device: "full", enc: &controlE2E{}}
	if empty.lifted() || empty.mayStillAct() {
		t.Error("an encrypted link with no gate is allowed to act")
	}
}

// Control taken away after a commit was admitted, while git's settings are being
// looked at, stops it before anything is staged.
func TestControlE2EChecksAgainWhereItActs(t *testing.T) {
	e, _, repo := actEnv(t)
	before := commitCount(t, repo)
	dirty(t, repo)
	was := scanPrograms
	t.Cleanup(func() { scanPrograms = was })
	w, _ := e.ctlOpen(t, "full")
	scanPrograms = func(dir string) (gitx.Report, error) {
		a := e.srv.deviceAccess("full")
		a.Control = false
		putAccess(t, e.srv, "full", a)
		return was(dir)
	}
	w.send(command{Cmd: "commit", Path: repo, Text: "too late", Challenge: w.challenge()})
	w.refusedWith(e2eNotAllowed)
	if commitCount(t, repo) != before {
		t.Error("committed after control was taken away")
	}
	if got := sealedGitRun(t, repo, "diff", "--cached", "--name-only"); got != "" {
		t.Errorf("staged after control was taken away: %s", got)
	}
}
