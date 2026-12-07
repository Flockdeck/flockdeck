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

// carryLen is how much of the end of one chunk is searched again with the
// next, so that a word split across two chunks is still found.
const carryLen = 64

// watchScreen reads a launch's output for the interrupted notice until its
// terminal's output ends. It holds no lock while it waits.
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
	seen := false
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
		text := stripEscapes(append(carry, p...))
		if len(p) >= carryLen {
			carry = append(carry[:0], p[len(p)-carryLen:]...)
		} else {
			carry = append(carry, p...)
			if len(carry) > carryLen {
				carry = carry[len(carry)-carryLen:]
			}
		}
		working := m.isWorking(s, launchID)
		switch {
		case !working:
			seen = false
		case strings.Contains(text, interruptedWord):
			seen = true
		}
	}
}

func (m *Manager) isWorking(s *session, launchID string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return s.LaunchID == launchID && s.State == proto.StateWorking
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
