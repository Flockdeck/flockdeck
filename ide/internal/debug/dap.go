// Package debug runs a project's run configuration under a debug adapter and
// answers the debug.* methods from it. The window never speaks the Debug
// Adapter Protocol: the host does, and passes on only what the methods ask.
package debug

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"

	"github.com/jmwri/flockdeck/ide/internal/jsonbound"
	"github.com/jmwri/flockdeck/internal/guard"
)

// maxMessage is the largest DAP message read from an adapter.
const maxMessage = 4 << 20

// maxValues bounds the objects and arrays in one message, whatever its
// command or event: the largest a session asks for (a stack of
// MaxDebugFrames, a page of variables, the threads of a program with
// thousands of goroutines) holds a few tens of thousands.
const maxValues = 100_000

// errTooLarge ends a session whose adapter sent more than maxMessage.
var errTooLarge = errors.New("the debugger sent more than Flockdeck reads")

// errAdapterGone ends a session whose adapter closed its connection without
// saying the session was over, as one that crashed does.
var errAdapterGone = errors.New("the debugger stopped unexpectedly")

// errNoAnswer is a request the adapter did not answer in the time it had.
var errNoAnswer = errors.New("the debugger did not answer in time")

// Message is one DAP message, as read or written.
type Message struct {
	Seq        int             `json:"seq"`
	Type       string          `json:"type"`
	Command    string          `json:"command,omitempty"`
	Arguments  json.RawMessage `json:"arguments,omitempty"`
	RequestSeq int             `json:"request_seq,omitempty"`
	Success    bool            `json:"success"`
	Message    string          `json:"message,omitempty"`
	Body       json.RawMessage `json:"body,omitempty"`
	Event      string          `json:"event,omitempty"`
}

// maxHeaders is the most header bytes one message may have.
const maxHeaders = 8 << 10

// ReadMessage reads one framed message: headers, a blank line, then
// Content-Length bytes of JSON.
func ReadMessage(r *bufio.Reader) (Message, error) {
	n, read := -1, 0
	for {
		line, err := r.ReadSlice('\n')
		read += len(line)
		if errors.Is(err, bufio.ErrBufferFull) || read > maxHeaders {
			return Message{}, errTooLarge
		}
		if err != nil {
			return Message{}, err
		}
		text := strings.TrimRight(string(line), "\r\n")
		if text == "" {
			break
		}
		if name, value, ok := strings.Cut(text, ":"); ok && strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			if n, err = strconv.Atoi(strings.TrimSpace(value)); err != nil {
				n = -1
			}
		}
	}
	if n < 0 {
		return Message{}, fmt.Errorf("a message without a usable Content-Length")
	}
	if n > maxMessage {
		return Message{}, errTooLarge
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return Message{}, err
	}
	if jsonbound.TooManyValues(body, maxValues) {
		return Message{}, errTooLarge
	}
	var m Message
	if err := json.Unmarshal(body, &m); err != nil {
		return Message{}, fmt.Errorf("a message that is not JSON: %w", err)
	}
	return m, nil
}

// WriteMessage writes one framed message.
func WriteMessage(w io.Writer, m Message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "Content-Length: %d\r\n\r\n%s", len(b), b)
	return err
}

// client sends requests to an adapter and matches the responses. Events go
// to a channel, so a handler may call back without blocking the reader.
type client struct {
	conn   io.ReadWriteCloser
	events chan Message
	// children takes a child session the adapter asks for and says whether
	// it was taken; nil refuses every one.
	children func(json.RawMessage) bool

	wmu sync.Mutex // writes

	mu      sync.Mutex
	seq     int
	waiting map[int]chan Message
	err     error
	done    chan struct{}
}

func newClient(conn io.ReadWriteCloser, children func(json.RawMessage) bool) *client {
	c := &client{conn: conn, events: make(chan Message, 64), children: children, waiting: map[int]chan Message{}, done: make(chan struct{})}
	go c.read()
	return c
}

func (c *client) read() {
	defer guard.Recover("reading a debug adapter")
	r := bufio.NewReaderSize(c.conn, 64<<10)
	var err error
	for {
		var m Message
		if m, err = ReadMessage(r); err != nil {
			break
		}
		switch m.Type {
		case "response":
			c.mu.Lock()
			ch := c.waiting[m.RequestSeq]
			delete(c.waiting, m.RequestSeq)
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		case "event":
			select {
			case c.events <- m:
			case <-c.done:
			}
		case "request":
			// The one reverse request allowed is startDebugging, where the
			// session takes children; runInTerminal never is. Answered here,
			// so a flood of them waits on the reader alone.
			if m.Command == "startDebugging" && c.children != nil && c.children(m.Arguments) {
				_ = c.write(Message{Type: "response", RequestSeq: m.Seq, Command: m.Command, Success: true})
				continue
			}
			_ = c.write(Message{Type: "response", RequestSeq: m.Seq, Command: m.Command, Message: "Flockdeck does not allow " + m.Command})
		}
	}
	c.close(err)
	// Only the reader sends events, so only it closes the channel.
	close(c.events)
}

// close ends the connection once, failing every request still waiting.
func (c *client) close(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return
	}
	if err == nil || errors.Is(err, io.EOF) {
		err = errors.New("the debugger has ended")
	}
	c.err = err
	c.conn.Close()
	for seq, ch := range c.waiting {
		close(ch)
		delete(c.waiting, seq)
	}
	close(c.done)
}

// failure is why the connection ended, once it has.
func (c *client) failure() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *client) write(m Message) error {
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return c.err
	}
	c.seq++
	m.Seq = c.seq
	c.mu.Unlock()
	c.wmu.Lock()
	defer c.wmu.Unlock()
	return WriteMessage(c.conn, m)
}

// call sends a request and decodes the response's body into body, if given.
// A response that failed is an error with the adapter's message.
func (c *client) call(ctx context.Context, command string, args, body any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	ch := make(chan Message, 1)
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return c.err
	}
	c.seq++
	seq := c.seq
	c.waiting[seq] = ch
	c.mu.Unlock()
	c.wmu.Lock()
	err = WriteMessage(c.conn, Message{Seq: seq, Type: "request", Command: command, Arguments: raw})
	c.wmu.Unlock()
	if err != nil {
		c.close(err)
		return c.failure()
	}
	select {
	case m, ok := <-ch:
		if !ok {
			return c.failure()
		}
		if !m.Success {
			if m.Message == "" {
				m.Message = command + " failed"
			}
			return errors.New(m.Message)
		}
		if body != nil && len(m.Body) > 0 {
			return json.Unmarshal(m.Body, body)
		}
		return nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.waiting, seq)
		c.mu.Unlock()
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errNoAnswer
		}
		return ctx.Err()
	}
}
