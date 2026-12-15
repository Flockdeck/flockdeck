package claude

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/term"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

// Esc during a reply sends no hook: Claude writes "Interrupted" and waits for
// the next prompt. The only sign of it is on the screen, so each session's
// output is read for that word. A session still working is marked idle once
// the word has been written and the screen has then been quiet for quietFor;
// while Claude works its spinner redraws several times a second, so output
// that goes on never leaves a session idle by mistake.
const quietFor = 2 * time.Second

// interruptedWord is the notice Claude writes when a reply is interrupted.
const interruptedWord = "Interrupted"

// OutputReader reads what a terminal writes, as term.Reader does.
type OutputReader interface {
	Next(ctx context.Context) ([]byte, error)
	Close()
}

// Outputs is a Terminal whose output can be read. What the reader holds is
// counted against budget, and replay is how many bytes of earlier output it
// starts with.
type Outputs interface {
	Output(budget term.Budget) (r OutputReader, replay int, err error)
}

// maxScreenHeld is what the readers of all sessions' screens may hold at once.
// Each holds at least the replay it starts with; one that would hold more is
// dropped and attached again.
const maxScreenHeld = 64 << 20

// screenBudget counts what the screen readers hold, as api.Conn.Reserve does
// for a client.
type screenBudget struct {
	mu   sync.Mutex
	held int64
	max  int64 // 0 is maxScreenHeld
}

func (b *screenBudget) reserve(n int64) (func(), error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.held+n > cmp.Or(b.max, maxScreenHeld) {
		return nil, errScreensFull
	}
	b.held += n
	return sync.OnceFunc(func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.held -= n
	}), nil
}

var errScreensFull = errors.New("claude: the screen readers hold all they may")

// errNotAttached is what screenOutput.Next fails with when ctx ends while it
// waits to attach a reader again. The screen may have changed meanwhile, so
// its quiet says nothing.
var errNotAttached = errors.New("claude: the screen reader is not attached")

// reattachAfter is how long a screen reader that could not be attached waits
// to try again.
const reattachAfter = time.Second

// screenOutput reads a terminal's output as the watcher needs it: counted
// against the host's budget for screens, attached again when it falls behind
// or is refused room, and without the replay of what came before, which has
// been read already or belongs to an earlier launch.
type screenOutput struct {
	o      Outputs
	budget term.Budget
	retry  time.Duration
	r      OutputReader
	skip   int
}

func (s *screenOutput) Next(ctx context.Context) ([]byte, error) {
	for {
		if s.r == nil {
			r, replay, err := s.o.Output(s.budget)
			if err != nil {
				select {
				case <-time.After(s.retry):
					continue
				case <-ctx.Done():
					return nil, errNotAttached
				}
			}
			s.r, s.skip = r, replay
		}
		p, err := s.r.Next(ctx)
		if errors.Is(err, term.ErrLagged) {
			// What was written meanwhile is lost; the watcher goes on with
			// what follows.
			s.r.Close()
			s.r = nil
			continue
		}
		if err != nil {
			return nil, err
		}
		if s.skip >= len(p) {
			s.skip -= len(p)
			continue
		}
		p, s.skip = p[s.skip:], 0
		return p, nil
	}
}

func (s *screenOutput) Close() {
	if s.r != nil {
		s.r.Close()
	}
}

// A permission answered Yes in the terminal sends no hook until the tool has
// run. While the dialog is up the screen is still apart from what is typed
// into it; once the tool runs Claude draws its spinner, whose line says "esc
// to interrupt", and redraws it several times a second. A session waiting for
// a permission whose screen shows that line and keeps changing for goingFor,
// with no gap of more than gapFor, is working again.
const (
	goingFor      = 1500 * time.Millisecond
	spinnerPhrase = "esc to interrupt"
)

// carryLen is how much of the end of one chunk is searched again with the
// next, so that a word split across two chunks is still found.
const carryLen = 64

// carryOver is the last carryLen bytes of carry followed by p, kept in
// carry's storage.
func carryOver(carry, p []byte) []byte {
	if len(p) >= carryLen {
		return append(carry[:0], p[len(p)-carryLen:]...)
	}
	carry = append(carry, p...)
	if len(carry) > carryLen {
		carry = carry[len(carry)-carryLen:]
	}
	return carry
}

// screenText is the text of a terminal's output, chunk by chunk, with the end
// of the chunk before.
type screenText struct {
	carry []byte
	both  []byte // carry then the chunk, its storage reused
}

// next is the text of carry and p, without escapes.
func (s *screenText) next(p []byte) string {
	s.both = append(append(s.both[:0], s.carry...), p...)
	s.carry = carryOver(s.carry, p)
	return stripEscapes(s.both)
}

// watchScreen reads a launch's output for a question before it starts, the
// interrupted notice and the spinner until its terminal's output ends. It holds no lock while it waits.
func (m *Manager) watchScreen(s *session, launchID string, t Terminal) {
	defer func() {
		if p := recover(); p != nil {
			_ = guard.Recovered("reading a session's screen", p)
			m.lostScreen(s, launchID)
		}
	}()
	o, ok := t.(Outputs)
	if !ok {
		return
	}
	r := &screenOutput{o: o, budget: m.screens.reserve, retry: reattachAfter}
	defer r.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-t.Done()
		cancel()
	}()
	var screen screenText
	var was proto.SessionState   // the state at the last chunk
	seen := false                // the interrupted notice, while working
	var spinning, last time.Time // the spinner, while waiting for a permission
	gap := m.going * 2 / 3
	for {
		rctx, stop := ctx, context.CancelFunc(func() {})
		if seen {
			rctx, stop = context.WithTimeout(ctx, m.quiet)
		}
		p, err := r.Next(rctx)
		stop()
		if err != nil {
			switch {
			case ctx.Err() != nil:
				return
			case errors.Is(err, errNotAttached):
				// Unread output may have followed the notice: a new turn, say.
				// The interrupt cannot be told from that, so it is let go.
				seen = false
				continue
			case seen && errors.Is(err, context.DeadlineExceeded):
				m.interrupted(s, launchID)
				seen = false
				continue
			}
			return
		}
		state, kind := m.sawOutput(s, launchID)
		// A new turn: what the last one wrote, its notice among it, is not
		// searched again.
		if state == proto.StateWorking && was != proto.StateWorking {
			screen.carry = screen.carry[:0]
		}
		was = state
		text := screen.next(p)
		at := time.Now()
		if state != proto.StateWorking {
			seen = false
		} else if strings.Contains(text, interruptedWord) {
			seen = true
		}
		// Only a launch still starting can be held by a startup question;
		// searching every chunk of a working session for one cost most of
		// the text work.
		if state == proto.StateStarting && showsStartupPrompt(text) {
			m.heldAtStartup(s, launchID)
		}
		switch {
		case state != proto.StateWaiting || kind != proto.WaitPermission:
			spinning = time.Time{}
		case !spinning.IsZero() && at.Sub(last) > gap:
			spinning = time.Time{}
			fallthrough
		case spinning.IsZero():
			if strings.Contains(text, spinnerPhrase) {
				spinning = at
			}
		case at.Sub(spinning) >= m.going:
			m.approvedAtDesk(s, launchID)
			spinning = time.Time{}
		}
		last = at
	}
}

// sawOutput records output from a launch, a sign of life that takes away a
// mark of maybe being stuck, and gives what the launch is doing, as far as
// the host knows.
// screenLostNotice is the notice of a session whose screen the host stopped
// following.
const screenLostNotice = "Flockdeck stopped following this session's screen; restart the session to follow it again."

// lostScreen marks a launch whose screen watcher ended on a panic. Its waiting
// and finished states, and the notifications they bring, no longer follow
// the screen, and the session says so until it is started again. Starting
// the watcher again blindly could act twice on what it had read.
func (m *Manager) lostScreen(s *session, launchID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.LaunchID != launchID {
		return
	}
	s.screenLost, s.Notice = true, screenLostNotice
	m.changed(s)
	m.save()
}

func (m *Manager) sawOutput(s *session, launchID string) (proto.SessionState, proto.WaitKind) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.LaunchID != launchID {
		return "", ""
	}
	if s.alive(m.clock()) {
		m.changed(s)
	}
	return s.State, s.WaitingFor
}

// interrupted marks a launch that is still working as idle.
func (m *Manager) interrupted(s *session, launchID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.LaunchID != launchID || s.State != proto.StateWorking || m.openRequest(s.ID) != nil {
		return
	}
	s.setState(proto.StateIdle)
	s.Tool = ""
	m.tell(s)
	m.changed(s)
}

// approvedAtDesk marks a launch waiting for a permission as working on the
// tool it asked for.
func (m *Manager) approvedAtDesk(s *session, launchID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.LaunchID != launchID || s.State != proto.StateWaiting || s.WaitingFor != proto.WaitPermission {
		return
	}
	s.setState(proto.StateWorking)
	s.deskRan = true
	m.tell(s)
	m.changed(s)
}

// Asking says that the user is, or is no longer, being asked whether a helper
// the session wants may start. The session waits on the user meanwhile.
func (m *Manager) Asking(id string, asking bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.find(id)
	if err != nil {
		return
	}
	before := s.view()
	if asking {
		s.asking++
		if s.State == proto.StateWorking {
			s.setState(proto.StateWaiting)
			s.WaitingFor = proto.WaitSpawn
		}
	} else {
		s.asking = max(0, s.asking-1)
		if s.asking == 0 && s.State == proto.StateWaiting && s.WaitingFor == proto.WaitSpawn {
			s.setState(proto.StateWorking)
		}
	}
	if !same(before, s.view()) {
		m.tell(s)
		m.changed(s)
	}
}

// stripEscapes returns the text of terminal output without its control
// sequences and control characters.
func stripEscapes(p []byte) string {
	var b strings.Builder
	b.Grow(len(p))
	for i := 0; i < len(p); i++ {
		c := p[i]
		if c != 0x1b {
			if c >= 0x20 || c == '\n' {
				b.WriteByte(c)
			}
			continue
		}
		if i+1 >= len(p) {
			break
		}
		switch p[i+1] {
		case '[': // CSI: parameters, then a final byte 0x40 to 0x7e
			i += 2
			for i < len(p) && (p[i] < 0x40 || p[i] > 0x7e) {
				i++
			}
		case ']', 'P', '_', '^': // OSC and strings: to BEL or ESC \
			i += 2
			for i < len(p) && p[i] != 0x07 && !(p[i] == 0x1b && i+1 < len(p) && p[i+1] == '\\') {
				i++
			}
			if i < len(p) && p[i] == 0x1b {
				i++
			}
		default:
			i++
		}
	}
	return b.String()
}
