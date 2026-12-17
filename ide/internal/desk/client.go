package desk

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sync"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/guard"
)

// Client is a connection to the local host for the desktop app's own use: it
// calls methods and hears events as the page does, without a page. It is how
// the tray knows which sessions wait with the window closed.
type Client struct {
	ws     *websocket.Conn
	events chan proto.Notification
	// stale holds a mark once an event has been dropped, the reader having
	// been too slow for the buffer: what was missed is read again.
	stale chan struct{}

	mu      sync.Mutex
	nextID  uint64
	waiting map[uint64]chan proto.Response
	err     error // why the connection ended, once it has
	done    chan struct{}

	hello proto.HelloResult

	// devicesChanged is told of device.changed, while Sessions runs.
	devicesChanged func()
	// updated is told of host.update, while Sessions runs.
	updated func(proto.UpdateStatus)
}

// OnDevicesChanged has Sessions call f when the host's device list or its
// notices change, and after an event was dropped. f runs on Sessions' own
// goroutine, so it must not wait on the connection.
func (c *Client) OnDevicesChanged(f func()) {
	c.mu.Lock()
	c.devicesChanged = f
	c.mu.Unlock()
}

// OnUpdate has Sessions call f with the host's update status each time it
// changes. f runs on Sessions' own goroutine, so it must not wait on the
// connection.
func (c *Client) OnUpdate(f func(proto.UpdateStatus)) {
	c.mu.Lock()
	c.updated = f
	c.mu.Unlock()
}

func (c *Client) devices() {
	c.mu.Lock()
	f := c.devicesChanged
	c.mu.Unlock()
	if f != nil {
		f()
	}
}

// eventBuffer is how many events wait for a slow reader before one is
// dropped and the client marked stale.
var eventBuffer = 64

// Dial connects to the host at page, a URL as URL or Probe returns it, token
// included, and says hello as clientVersion.
func Dial(ctx context.Context, page, clientVersion string) (*Client, error) {
	u, err := url.Parse(page)
	if err != nil {
		return nil, err
	}
	if !loopback(u.Host) {
		return nil, fmt.Errorf("%s is not on this machine, and the token goes nowhere else", u.Host)
	}
	token, ok := tokenIn(u.Fragment)
	if !ok {
		return nil, errors.New("Flockdeck's address has no token")
	}
	origin := "http://" + u.Host
	ws, _, err := websocket.Dial(ctx, "ws://"+u.Host+proto.WSPath, &websocket.DialOptions{
		Subprotocols: []string{proto.Subprotocol, proto.TokenProtocolPrefix + token},
		HTTPHeader:   http.Header{"Origin": {origin}},
	})
	if err != nil {
		return nil, fmt.Errorf("connecting to Flockdeck: %w", err)
	}
	ws.SetReadLimit(proto.HeaderSize + proto.MaxControl)
	c := &Client{ws: ws, events: make(chan proto.Notification, eventBuffer), stale: make(chan struct{}, 1), waiting: map[uint64]chan proto.Response{}, done: make(chan struct{})}
	go c.read()
	if err := c.Call(ctx, "hello", proto.HelloParams{Major: proto.Major, Minor: proto.Minor, ClientVersion: clientVersion}, &c.hello); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// tokenIn is the token in a page URL's fragment.
func tokenIn(fragment string) (string, bool) {
	q, err := url.ParseQuery(fragment)
	if err != nil {
		return "", false
	}
	t := q.Get(proto.TokenFragment)
	return t, t != ""
}

// Events are the host's notifications, until the connection ends, when the
// channel is closed. A client that does not read them loses the ones that
// do not fit, as a page that falls behind would.
func (c *Client) Events() <-chan proto.Notification { return c.events }

// HostVersion is the version of the host, as its hello gave it.
func (c *Client) HostVersion() string { return c.hello.Version }

// Done is closed when the connection has ended.
func (c *Client) Done() <-chan struct{} { return c.done }

// Close ends the connection.
func (c *Client) Close() { _ = c.ws.CloseNow() }

// Call calls method and decodes its result into result, when that is not nil.
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	answer := make(chan proto.Response, 1)
	c.mu.Lock()
	if c.err != nil {
		c.mu.Unlock()
		return c.err
	}
	c.nextID++
	id := c.nextID
	c.waiting[id] = answer
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.waiting, id)
		c.mu.Unlock()
	}()
	body, err := json.Marshal(proto.Request{ID: id, Method: method, Params: raw})
	if err != nil {
		return err
	}
	frame, err := proto.Frame{Type: proto.FrameControl, Payload: body}.Encode()
	if err != nil {
		return err
	}
	if err := c.ws.Write(ctx, websocket.MessageBinary, frame); err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	select {
	case r := <-answer:
		if r.Error != nil {
			return fmt.Errorf("%s: %w", method, r.Error)
		}
		if result != nil {
			return json.Unmarshal(r.Result, result)
		}
		return nil
	case <-c.done:
		return fmt.Errorf("%s: %w", method, c.err)
	case <-ctx.Done():
		return ctx.Err()
	}
}

// read routes the host's answers to their calls and its events to Events.
// Streams are never opened, so control frames are all that arrive.
func (c *Client) read() {
	defer guard.Recover("reading the desk")
	err := c.readFrames()
	c.mu.Lock()
	c.err = fmt.Errorf("the connection to Flockdeck ended: %w", err)
	c.mu.Unlock()
	close(c.done)
	close(c.events)
}

func (c *Client) readFrames() error {
	for {
		_, b, err := c.ws.Read(context.Background())
		if err != nil {
			return err
		}
		f, err := proto.Decode(b)
		if err != nil {
			return err
		}
		if f.Type != proto.FrameControl {
			continue
		}
		var m struct {
			proto.Response
			Event string          `json:"event"`
			Data  json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(f.Payload, &m); err != nil {
			return err
		}
		if m.Event != "" {
			select {
			case c.events <- proto.Notification{Event: m.Event, Data: m.Data}:
			default:
				select {
				case c.stale <- struct{}{}:
				default:
				}
			}
			continue
		}
		c.mu.Lock()
		answer := c.waiting[m.ID]
		c.mu.Unlock()
		if answer != nil {
			answer <- m.Response
		}
	}
}

// Sessions keeps the host's sessions as its events change them, and calls
// changed with all of them each time, first with the list as it is now.
// After an event is dropped it reads the whole list again. It returns when the connection ends or ctx is done.
func (c *Client) Sessions(ctx context.Context, changed func([]proto.Session)) error {
	byID := map[string]proto.Session{}
	order := []string{}
	list := func() error {
		var l proto.SessionList
		if err := c.Call(ctx, "sessions.list", proto.Empty{}, &l); err != nil {
			return err
		}
		byID, order = map[string]proto.Session{}, order[:0]
		for _, s := range l.Sessions {
			byID[s.ID] = s
			order = append(order, s.ID)
		}
		return nil
	}
	all := func() []proto.Session {
		out := make([]proto.Session, 0, len(order))
		for _, id := range order {
			out = append(out, byID[id])
		}
		return out
	}
	if err := list(); err != nil {
		return err
	}
	changed(all())
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-c.stale:
			if err := list(); err != nil {
				return err
			}
			c.devices()
			changed(all())
		case n, ok := <-c.events:
			if !ok {
				return c.err
			}
			switch n.Event {
			case "session.changed":
				var s proto.Session
				if err := json.Unmarshal(n.Data, &s); err != nil {
					return err
				}
				was, had := byID[s.ID]
				if !had {
					order = append(order, s.ID)
				}
				// Left out while unchanged.
				if s.FilesTouched == nil {
					s.FilesTouched = was.FilesTouched
				}
				byID[s.ID] = s
			case "session.exited":
				// An exited session may have been closed as well, which only
				// the list says.
				if err := list(); err != nil {
					return err
				}
			case "device.changed":
				c.devices()
				continue
			case "host.update":
				var u proto.UpdateStatus
				c.mu.Lock()
				f := c.updated
				c.mu.Unlock()
				if f != nil && json.Unmarshal(n.Data, &u) == nil {
					f(u)
				}
				continue
			default:
				continue
			}
			changed(all())
		}
	}
}
