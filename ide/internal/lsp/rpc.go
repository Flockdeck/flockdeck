package lsp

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

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/proto"
)

// The JSON-RPC a language server speaks on its stdin and stdout.

const (
	maxMessage = 32 << 20
	// maxOutbox is how much may wait to be written to a server that has
	// stopped reading before it is given up on.
	maxOutbox = 64 << 20
)

var errGone = errors.New("lsp: the language server has stopped")

// answerLimit bounds what call decodes of one answer: its bytes, and its
// values, each object or array. An answer may be up to maxMessage, and a list
// of empty objects decodes to many times its size, so the methods whose lists
// the host cuts to a few hundred anyway refuse more than a real server sends.
type answerLimit struct{ bytes, values int }

var answerLimits = map[string]answerLimit{
	"textDocument/documentSymbol": {bytes: 4 << 20, values: 150_000},
	"workspace/symbol":            {bytes: 4 << 20, values: 50_000},
	"textDocument/references":     {bytes: 4 << 20, values: 50_000},
	"textDocument/definition":     {bytes: 4 << 20, values: 50_000},
	// What a client is shown is cut to maxResult, and an edit takes four
	// objects (the edit, its range and two positions), so these allow ten
	// times what could be passed on.
	"textDocument/codeAction":    {bytes: 8 << 20, values: 400_000},
	"codeAction/resolve":         {bytes: 8 << 20, values: 400_000},
	"textDocument/rename":        {bytes: 8 << 20, values: 400_000},
	"textDocument/inlayHint":     {bytes: 4 << 20, values: 100_000},
	"textDocument/signatureHelp": {bytes: 1 << 20, values: 20_000},
	"textDocument/prepareRename": {bytes: 64 << 10, values: 64},
}

// defaultAnswer bounds every other method: completion, hover, folding,
// formatting and any added later. A big completion list (some 15,000 items
// of four to eight values and a few hundred bytes each) or the edits that
// reformat a whole file of MaxLSPText come to about a third of it.
var defaultAnswer = answerLimit{bytes: 12 << 20, values: 300_000}

// limitOf is the bound on method's answer.
func limitOf(method string) answerLimit {
	if l, ok := answerLimits[method]; ok {
		return l
	}
	return defaultAnswer
}

var errAnswerTooLarge = api.Errorf(proto.CodeTooLarge, "the language server's answer is too large")

// tooManyValues reports whether the JSON in b holds more than max objects
// and arrays, counted without decoding it. Brackets inside strings are text.
func tooManyValues(b []byte, max int) bool {
	n, quoted, escaped := 0, false, false
	for _, c := range b {
		switch {
		case escaped:
			escaped = false
		case quoted:
			escaped = c == '\\'
			quoted = c != '"'
		case c == '"':
			quoted = true
		case c == '{' || c == '[':
			if n++; n > max {
				return true
			}
		}
	}
	return false
}

type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return e.Message }

type rpc struct {
	w io.WriteCloser
	// onCall answers a request of the server's; onNotify takes its
	// notifications, in the order they came.
	onCall   func(method string, params json.RawMessage) (any, *rpcError)
	onNotify func(method string, params json.RawMessage)

	mu     sync.Mutex
	next   int64
	wait   map[int64]chan message
	out    [][]byte
	outLen int
	wake   chan struct{}
	done   chan struct{}
	closed bool
}

func newRPC(w io.WriteCloser) *rpc {
	return &rpc{w: w, wait: map[int64]chan message{}, wake: make(chan struct{}, 1), done: make(chan struct{})}
}

// run reads until the server's output ends.
func (c *rpc) run(r io.Reader) {
	go c.write()
	defer c.close()
	br := bufio.NewReader(r)
	for {
		raw, err := readMessage(br)
		if err != nil {
			return
		}
		var m message
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		switch {
		case m.Method != "" && len(m.ID) > 0:
			res, rerr := c.onCall(m.Method, m.Params)
			reply := message{ID: m.ID, Error: rerr}
			if rerr == nil {
				b, err := json.Marshal(res)
				if err != nil {
					b = []byte("null")
				}
				reply.Result = b
			}
			c.send(reply)
		case m.Method != "":
			c.onNotify(m.Method, m.Params)
		default:
			id, err := strconv.ParseInt(string(m.ID), 10, 64)
			if err != nil {
				continue
			}
			c.mu.Lock()
			ch := c.wait[id]
			delete(c.wait, id)
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
		}
	}
}

func readMessage(br *bufio.Reader) ([]byte, error) {
	length := -1
	for i := 0; ; i++ {
		line, err := br.ReadSlice('\n')
		if err != nil || i > 32 {
			return nil, errGone
		}
		s := strings.TrimSpace(string(line))
		if s == "" {
			break
		}
		name, value, ok := strings.Cut(s, ":")
		if ok && strings.EqualFold(name, "Content-Length") {
			if length, err = strconv.Atoi(strings.TrimSpace(value)); err != nil {
				return nil, errGone
			}
		}
	}
	if length < 0 || length > maxMessage {
		return nil, errGone
	}
	b := make([]byte, length)
	_, err := io.ReadFull(br, b)
	return b, err
}

// send queues a message. It never blocks.
func (c *rpc) send(m message) {
	m.JSONRPC = "2.0"
	body, err := json.Marshal(m)
	if err != nil {
		return
	}
	b := append(fmt.Appendf(nil, "Content-Length: %d\r\n\r\n", len(body)), body...)
	c.mu.Lock()
	full := c.outLen+len(b) > maxOutbox
	if !c.closed && !full {
		c.out = append(c.out, b)
		c.outLen += len(b)
	}
	c.mu.Unlock()
	if full {
		c.close()
		return
	}
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *rpc) write() {
	for {
		c.mu.Lock()
		var b []byte
		if len(c.out) > 0 {
			b, c.out = c.out[0], c.out[1:]
			c.outLen -= len(b)
		}
		c.mu.Unlock()
		if b == nil {
			select {
			case <-c.wake:
				continue
			case <-c.done:
				return
			}
		}
		if _, err := c.w.Write(b); err != nil {
			c.close()
			return
		}
	}
}

func (c *rpc) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	close(c.done)
	_ = c.w.Close()
}

func (c *rpc) notify(method string, params any) {
	b, err := json.Marshal(params)
	if err != nil {
		return
	}
	c.send(message{Method: method, Params: b})
}

// call asks the server and decodes its answer into result, which may be nil.
func (c *rpc) call(ctx context.Context, method string, params, result any) error {
	b, err := json.Marshal(params)
	if err != nil {
		return err
	}
	ch := make(chan message, 1)
	c.mu.Lock()
	c.next++
	id := c.next
	c.wait[id] = ch
	c.mu.Unlock()
	raw := json.RawMessage(strconv.FormatInt(id, 10))
	c.send(message{ID: raw, Method: method, Params: b})
	select {
	case m := <-ch:
		if m.Error != nil {
			return m.Error
		}
		if result == nil || len(m.Result) == 0 {
			return nil
		}
		if l := limitOf(method); len(m.Result) > l.bytes || tooManyValues(m.Result, l.values) {
			return errAnswerTooLarge
		}
		return json.Unmarshal(m.Result, result)
	case <-c.done:
		return errGone
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.wait, id)
		c.mu.Unlock()
		c.notify("$/cancelRequest", map[string]any{"id": id})
		return ctx.Err()
	}
}
