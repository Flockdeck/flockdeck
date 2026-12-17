package proto

import (
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/jmwri/flockdeck/ide/proto/wire"
)

// Version of the protocol. A change of Major breaks older clients. Minor
// counts what was added, which a client checks before it offers something a
// host older than it does not have (web/src/app/hostcaps.ts):
//
//   - 1: term.rename, lsp.external, an answer's Typed, and CodeLowMemory
//     with StartAnyway.
//   - 2: providers: the providers methods, settings.setProvider, the
//     provider.status event, and the provider of a session, role and
//     project.
//   - 3: limits: the limited session state, limits.get and the
//     limits.changed event, sessions.moveTo, the limited push kind, and
//     the providers.changed event.
//   - 4: events.want, with which a client names the events it reads.
//   - 5: requests may follow hello before its answer, and are served
//     after it.
//   - 6: an answer's Answers, every question of a request at once.
//   - 7: files.find, the command box's files found by the host.
//   - 8: push.showing's Focused, a window with the focus holding pushes.
//   - 9: a connection with no successful hello 30 seconds after it
//     opened is closed.
//   - 10: Session's Writes, the files it changed last and when.
//   - 11: vcs.commit's Staged, a commit of what is staged of each path.
//   - 12: vcs.init, a project folder in no repository made one.
//   - 13: vcs.status's StaleLock and vcs.unlock, an index.lock a stopped
//     git left removed.
//   - 14: team.tree's PerSession and OnComputer, the helper limits.
//   - 15: providers.cancelPull, a model's download ended.
//   - 16: vcs.worktreeDiff's From, the files that differ between two commits.
//   - 17: vcs.shelve's Left, the files written while a shelf was made, left
//     as they are.
//   - 18: an error's Reason, what a refusal is without reading its words.
//   - 19: vcs.stashDrop's StashDropped and vcs.stashRestore, and
//     vcs.tagDelete's Object and vcs.tagRestore, a dropped stash or deleted
//     tag put back.
//   - 20: sessions.queue's Was, a queued prompt changed meanwhile not
//     replaced.
//   - 21: RemoteState's DefaultRelay, the relay Settings can go back to.
//   - 22: provider kind mlxasm, with its settings, and ProviderPreset's
//     Unavailable.
//   - 23: limits.clear, a limit with no reset time ended by the person.
//   - 24: sessions.moveTo's AfterTurn and Session's MovingTo, a move that
//     waits for the turn to end.
//   - 25: Helper's Checkout and Branch, the work of a helper whose session
//     ended, kept for Team to review or discard.
const (
	Major = 1
	Minor = 25
)

// How a local client connects.
const (
	WSPath              = "/ws"
	Subprotocol         = "flockdeck.v1"
	TokenProtocolPrefix = "token."
	TokenFragment       = "token" // name in the printed address's fragment
)

// Frame types.
const (
	FrameControl byte = 1 // JSON on stream 0
	FrameData    byte = 2 // bytes on a stream
	FrameWindow  byte = 3 // 4 byte big-endian credit being returned
	FrameClose   byte = 4 // this direction is finished; empty payload
	FrameReset   byte = 5 // the stream is over; JSON Error payload
)

// Sizes of frames and streams.
const (
	HeaderSize   = wire.HeaderSize
	MaxData      = 64 << 10        // largest data payload
	MaxControl   = wire.MaxControl // largest control or reset payload
	StreamWindow = 256 << 10       // starting credit of each direction of a stream
)

// ErrFrame is what every malformed frame is refused with.
var ErrFrame = errors.New("proto: bad frame")

// Frame is one WebSocket message.
type Frame struct {
	Type    byte
	Stream  uint32
	Payload []byte
}

func (f Frame) check() error {
	bad := func(why string) error {
		return fmt.Errorf("%w: type %d, stream %d, %d bytes: %s", ErrFrame, f.Type, f.Stream, len(f.Payload), why)
	}
	limit := MaxControl
	switch f.Type {
	case FrameControl:
		if f.Stream != 0 {
			return bad("control frames use stream 0")
		}
	case FrameData, FrameWindow, FrameClose, FrameReset:
		if f.Stream == 0 {
			return bad("stream 0 carries only control frames")
		}
	default:
		return bad("unknown type")
	}
	switch f.Type {
	case FrameData:
		limit = MaxData
	case FrameWindow:
		if len(f.Payload) != 4 {
			return bad("a window frame holds 4 bytes")
		}
	case FrameClose:
		limit = 0
	}
	if len(f.Payload) > limit {
		return bad("payload too large")
	}
	return nil
}

// Encode returns the frame as one message.
func (f Frame) Encode() ([]byte, error) {
	if err := f.check(); err != nil {
		return nil, err
	}
	b := make([]byte, HeaderSize+len(f.Payload))
	b[0] = f.Type
	binary.BigEndian.PutUint32(b[1:HeaderSize], f.Stream)
	copy(b[HeaderSize:], f.Payload)
	return b, nil
}

// Decode reads one message. The payload shares b's memory.
func Decode(b []byte) (Frame, error) {
	if len(b) < HeaderSize {
		return Frame{}, fmt.Errorf("%w: %d bytes is shorter than the header", ErrFrame, len(b))
	}
	f := Frame{Type: b[0], Stream: binary.BigEndian.Uint32(b[1:HeaderSize]), Payload: b[HeaderSize:]}
	if err := f.check(); err != nil {
		return Frame{}, err
	}
	return f, nil
}

// Window is the frame that returns n bytes of credit on a stream.
func Window(stream, n uint32) Frame {
	return Frame{Type: FrameWindow, Stream: stream, Payload: binary.BigEndian.AppendUint32(nil, n)}
}

// Credit is the number of bytes a window frame returns.
func (f Frame) Credit() uint32 {
	if f.Type != FrameWindow || len(f.Payload) != 4 {
		return 0
	}
	return binary.BigEndian.Uint32(f.Payload)
}
