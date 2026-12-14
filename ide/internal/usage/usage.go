// Package usage keeps what the status line of each session has reported: how
// close the sign-in is to its limits, what each session has cost and how full
// its context is. Nothing is read until the user turns it on, and nothing here
// is fetched from anywhere.
package usage

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/statefile"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/spend"
)

// maxForgotten bounds the ended sessions remembered, which only matter for the
// moment after each ends.
const maxForgotten = 64

// forgetFor is how long after a session ends its reports are ignored. A
// report on its way when it ended arrives within it. A session resumed later
// has the same id, the conversation's, and reports again.
const forgetFor = 5 * time.Second

// One sign-in per host: the limits are its own.
const account = "claude"

// publishEvery is the least time between two usage.changed events. A
// session's status line reports several times a second while Claude writes.
const publishEvery = time.Second

// windows are the limits Claude Code reports, in the order they are listed.
var windows = []string{"five_hour", "seven_day"}

// Book holds the reports in memory and the switch on disk.
type Book struct {
	path      string
	broadcast func(string, any)
	now       func() time.Time
	// after runs a late publish; tests replace it.
	after func(time.Duration, func())

	mu      sync.Mutex
	enabled bool
	spend   *spend.Book
	context map[string]int // percent, by session
	// model is what each session runs on now, as its status line names it.
	// Only those in order are shown.
	model map[string]string
	order []string    // sessions that have reported
	last  proto.Usage // as last broadcast
	// sentAt is when last went out, and late says a publish is waiting for
	// publishEvery to pass since then.
	sentAt time.Time
	late   bool
	// kept are the limits as the last forgotten session saw them, shown
	// while no session still known reports any: they are the sign-in's.
	kept []proto.UsageWindow
	// forgotten are the sessions Forget dropped, newest last, so that a report
	// sent just before a session ended does not bring it back.
	forgotten []forgot
}

// Open reads the switch from dir. It is off unless the user turned it on.
func Open(dir string, broadcast func(string, any)) (*Book, error) {
	if broadcast == nil {
		broadcast = func(string, any) {}
	}
	b := &Book{path: filepath.Join(dir, "usage.json"), broadcast: broadcast, now: time.Now,
		after: func(d time.Duration, f func()) { time.AfterFunc(d, f) },
		spend: spend.NewBook(), context: map[string]int{}, model: map[string]string{}}
	var saved struct {
		StatusLine bool `json:"statusLine"`
	}
	if _, _, err := statefile.Recover(b.path, &saved); err != nil {
		return nil, err
	}
	b.enabled = saved.StatusLine
	return b, nil
}

// Enabled says whether new launches report through the status line.
func (b *Book) Enabled() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.enabled
}

// SetStatusLine turns reading on or off. Off also forgets what was read.
func (b *Book) SetStatusLine(on bool) (proto.Usage, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := statefile.Save(b.path, map[string]bool{"statusLine": on}); err != nil {
		return proto.Usage{}, err
	}
	b.enabled = on
	if !on {
		b.spend, b.context, b.order, b.kept = spend.NewBook(), map[string]int{}, nil, nil
		b.model = map[string]string{}
	}
	b.publish()
	return b.last, nil
}

// payload is what is read of what Claude Code gives a status line.
type payload struct {
	Conversation string `json:"session_id"`
	Cost         struct {
		USD *float64 `json:"total_cost_usd"`
	} `json:"cost"`
	Model struct {
		ID   string `json:"id"`
		Name string `json:"display_name"`
	} `json:"model"`
	Context struct {
		Used  *float64 `json:"used_percentage"`
		Input int64    `json:"total_input_tokens"`
		Out   int64    `json:"total_output_tokens"`
	} `json:"context_window"`
	Limits map[string]struct {
		Used     *float64 `json:"used_percentage"`
		ResetsAt float64  `json:"resets_at"` // Unix seconds
	} `json:"rate_limits"`
}

// Report records one status line payload of a session.
func (b *Book) Report(sessionID string, raw []byte) error {
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.enabled || b.ended(sessionID) {
		// A session launched before the switch was turned off, or one that
		// ended while its last report was on the way.
		return nil
	}
	r := spend.Report{Pane: sessionID, Conversation: p.Conversation, Account: account, Cumulative: true,
		Tokens: spend.Tokens{In: max(p.Context.Input, 0), Out: max(p.Context.Out, 0)}}
	if usd := p.Cost.USD; usd != nil && *usd > 0 && *usd <= spend.MaxSessionCost {
		r.Cost = spend.Cost{USD: *usd, Known: true, Source: "agent"}
	}
	for _, name := range windows {
		if w, ok := p.Limits[name]; ok && w.Used != nil {
			window := spend.Window{Account: account, Name: name, Used: *w.Used, Percent: true}
			if w.ResetsAt > 0 {
				window.ResetsAt = time.Unix(int64(w.ResetsAt), 0)
			}
			r.Windows = append(r.Windows, window)
		}
	}
	b.spend.Add(r, b.now())
	if used := p.Context.Used; used != nil {
		b.context[sessionID] = int(math.Round(max(0, min(100, *used))))
	} else {
		delete(b.context, sessionID)
	}
	if !slices.Contains(b.order, sessionID) {
		b.order = append(b.order, sessionID)
	}
	if name := modelName(p.Model.Name, p.Model.ID); name != "" {
		b.model[sessionID] = name
	}
	// A session no longer listed takes its model with it.
	maps.DeleteFunc(b.model, func(id, _ string) bool { return !slices.Contains(b.order, id) })
	b.publish()
	return nil
}

// Forget drops what a session that has ended reported, so the list holds the
// sessions there are and not every one the host has run.
func (b *Book) Forget(sessionID string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	// Also one that has not reported: its first report may be on its way.
	b.forgotten = append(b.forgotten, forgot{sessionID, b.now()})
	if len(b.forgotten) > maxForgotten {
		b.forgotten = b.forgotten[len(b.forgotten)-maxForgotten:]
	}
	if !slices.Contains(b.order, sessionID) {
		return
	}
	if w := b.view().Windows; len(w) > 0 {
		b.kept = w
	}
	b.order = slices.DeleteFunc(b.order, func(id string) bool { return id == sessionID })
	delete(b.context, sessionID)
	delete(b.model, sessionID)
	b.spend.Retain(func(pane string) bool { return pane != sessionID })
	b.publish()
}

type forgot struct {
	id string
	at time.Time
}

// ended reports whether the session ended a moment ago.
func (b *Book) ended(sessionID string) bool {
	now := b.now()
	return slices.ContainsFunc(b.forgotten, func(f forgot) bool { return f.id == sessionID && now.Sub(f.at) < forgetFor })
}

// modelName is the first of the names that can be shown: one line, at most 60
// characters, nothing a screen would not show.
func modelName(names ...string) string {
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n != "" && utf8.RuneCountInString(n) <= 60 && !api.Hidden(n, "") {
			return n
		}
	}
	return ""
}

// view is what there is to show. The caller holds b.mu.
func (b *Book) view() proto.Usage {
	u := proto.Usage{StatusLine: b.enabled, Windows: []proto.UsageWindow{}, Sessions: []proto.SessionUsage{}}
	seen := map[string]bool{}
	for _, id := range b.order {
		s := proto.SessionUsage{ID: id, Model: b.model[id]}
		if pct, ok := b.context[id]; ok {
			s.ContextPercent = &pct
		}
		if v := b.spend.Pane(id, b.now()); v != nil {
			// In cents, as it is shown: a change below one is no change.
			s.CostUSD = math.Round(v.USD*100) / 100
			for _, w := range v.Windows {
				if !seen[w.Name] {
					seen[w.Name] = true
					u.Windows = append(u.Windows, proto.UsageWindow{Name: w.Name, Percent: int(w.Pct), ResetsAt: w.ResetsAt})
				}
			}
		}
		u.Sessions = append(u.Sessions, s)
	}
	if len(u.Windows) == 0 {
		now := b.now().Unix()
		for _, w := range b.kept {
			if w.ResetsAt == 0 || w.ResetsAt > now {
				u.Windows = append(u.Windows, w)
			}
		}
	}
	slices.SortFunc(u.Windows, func(x, y proto.UsageWindow) int {
		return slices.Index(windows, x.Name) - slices.Index(windows, y.Name)
	})
	return u
}

// publish tells clients when what they show has changed, at most once each
// publishEvery: a change sooner goes out once that has passed, as the view is
// then. The caller holds b.mu, so the events go out in order; broadcast must
// not block.
func (b *Book) publish() {
	u := b.view()
	if b.late || reflect.DeepEqual(u, b.last) {
		return
	}
	if wait := publishEvery - b.now().Sub(b.sentAt); wait > 0 {
		b.late = true
		b.after(wait, func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.late = false
			b.publish()
		})
		return
	}
	b.last, b.sentAt = u, b.now()
	b.broadcast("usage.changed", u)
}

// Get is what there is to show now. A window that has reset is gone from it.
func (b *Book) Get() proto.Usage {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.view()
}

// Register adds the usage methods to srv.
func Register(srv *api.Server, b *Book) {
	srv.Handle("usage.get", api.Func(func(context.Context, *api.Conn, proto.Empty) (proto.Usage, error) {
		return b.Get(), nil
	}))
	srv.Handle("usage.setStatusLine", api.Func(func(_ context.Context, _ *api.Conn, p proto.UsageSetParams) (proto.Usage, error) {
		return b.SetStatusLine(p.On)
	}))
}
