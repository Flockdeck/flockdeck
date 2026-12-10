package claude

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/proto"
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

// Outputs is a Terminal whose output can be read.
type Outputs interface {
	Output() OutputReader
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

// watchScreen reads a launch's output for the interrupted notice and the
// spinner until its terminal's output ends. It holds no lock while it waits.
func (m *Manager) watchScreen(s *session, launchID string, t Terminal) {
	o, ok := t.(Outputs)
	if !ok {
		return
	}
	r := o.Output()
	defer r.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-t.Done()
		cancel()
	}()
	var carry []byte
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
			if seen && errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
				m.interrupted(s, launchID)
				seen = false
				continue
			}
			return
		}
		state, kind := m.screenState(s, launchID)
		// A new turn: what the last one wrote, its notice among it, is not
		// searched again.
		if state == proto.StateWorking && was != proto.StateWorking {
			carry = carry[:0]
		}
		was = state
		text := stripEscapes(append(carry, p...))
		if len(p) >= carryLen {
			carry = append(carry[:0], p[len(p)-carryLen:]...)
		} else {
			carry = append(carry, p...)
			if len(carry) > carryLen {
				carry = carry[len(carry)-carryLen:]
			}
		}
		at := time.Now()
		if state != proto.StateWorking {
			seen = false
		} else if strings.Contains(text, interruptedWord) {
			seen = true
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

// screenState is what a launch is doing, as far as the host knows.
func (m *Manager) screenState(s *session, launchID string) (proto.SessionState, proto.WaitKind) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.LaunchID != launchID {
		return "", ""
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
