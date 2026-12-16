package trust

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/diskroom"
	"github.com/jmwri/flockdeck/ide/internal/redact"
	"github.com/jmwri/flockdeck/internal/store"
)

const (
	auditFile   = "audit.jsonl"
	auditMax    = 10 << 20
	countPeriod = time.Minute
	// maxCounted bounds the causes being counted at once.
	maxCounted = 256
)

// Actions of the audit log.
const (
	ActionPairLink = "pair_link"
	ActionPair     = "pair"
	ActionVerify   = "verify"
	ActionRole     = "role"
	// ActionConfirm is a device paired by email confirmed at the computer.
	ActionConfirm = "confirm"
	ActionRevoke  = "revoke"
	ActionConnect = "connect"
	ActionRefused = "refused"
	ActionExpire  = "expire"
	ActionEnable  = "enable"
	ActionDisable = "disable"
	// ActionEmailPairing is the email pairing setting changed; its outcome
	// is "on" or "off".
	ActionEmailPairing = "email_pairing"
)

// OutcomeOK is the outcome of what was done. A refusal's outcome is its reason
// code, from a fixed list, never text from the peer or the relay.
const OutcomeOK = "ok"

// Entry is one line of audit.jsonl. It holds no secret, token, key or terminal
// text.
type Entry struct {
	Time     string `json:"time"`
	DeviceID string `json:"deviceId,omitempty"` // who: a device or Shell
	Action   string `json:"action"`
	Target   string `json:"target,omitempty"`
	Outcome  string `json:"outcome"`
	Count    int    `json:"count,omitempty"` // repeats counted into this line
}

type counted struct {
	since time.Time
	more  int
	timer *time.Timer
}

// Audit appends to audit.jsonl, rotating it once at 10 MB (section 7).
type Audit struct {
	path string
	log  *log.Logger
	disk *diskroom.Watch
	// appendLine adds a line to the file; a test makes it fail.
	appendLine func(path string, line []byte) error

	mu     sync.Mutex
	count  map[Entry]*counted
	max    int64
	period time.Duration
	closed bool
}

// OpenAudit is the log in dir. The file is made at the first line. A line the
// disk refuses is told to disk, which may be nil, and not logged each time.
func OpenAudit(dir string, logger *log.Logger, disk *diskroom.Watch) *Audit {
	if logger == nil {
		logger = log.New(io.Discard, "", 0)
	}
	return &Audit{path: filepath.Join(dir, auditFile), log: logger, disk: disk, appendLine: store.AppendLine, count: map[Entry]*counted{}, max: auditMax, period: countPeriod}
}

// Path is the file the log is downloaded from; the older part is Path()+".1".
func (a *Audit) Path() string { return a.path }

// Write adds a line now.
func (a *Audit) Write(e Entry) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.writeLocked(e)
}

// Repeated writes the first of its like at once and counts those that follow
// within a minute into one more line, so that hammering the host cannot rotate
// older entries away.
func (a *Audit) Repeated(e Entry) {
	e.Time, e.Count = "", 0
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.count[e]; c != nil {
		c.more++
		return
	}
	if len(a.count) >= maxCounted {
		// Too many causes to tell apart: count them by action and outcome.
		e = Entry{Action: e.Action, Outcome: e.Outcome}
		if c := a.count[e]; c != nil {
			c.more++
			return
		}
	}
	a.writeLocked(e)
	if a.closed {
		return
	}
	c := &counted{since: time.Now()}
	a.count[e] = c
	c.timer = time.AfterFunc(a.period, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.count[e] == c {
			a.settleLocked(e, c)
		}
	})
}

func (a *Audit) settleLocked(e Entry, c *counted) {
	delete(a.count, e)
	c.timer.Stop()
	if c.more > 0 {
		e.Count = c.more
		a.writeLocked(e)
	}
}

// Close writes what is still being counted.
func (a *Audit) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for e, c := range a.count {
		a.settleLocked(e, c)
	}
	a.closed = true
}

func (a *Audit) writeLocked(e Entry) {
	e.Time = time.Now().UTC().Format(time.RFC3339)
	// A target names what was done to: a device, a branch, a folder. It is
	// redacted all the same, as the log is downloaded to be looked at.
	e.Target = redact.Text(e.Target)
	line, err := json.Marshal(e)
	if err != nil {
		a.log.Printf("trust: audit: %v", err)
		return
	}
	if fi, err := os.Stat(a.path); err == nil && fi.Size()+int64(len(line))+1 > a.max {
		if err := os.Rename(a.path, a.path+".1"); err != nil {
			a.log.Printf("trust: audit: %v", err)
		}
	}
	if err := a.appendLine(a.path, line); err != nil {
		if !a.disk.Refused("the audit log", err) {
			a.log.Printf("trust: audit: %v", err)
		}
		return
	}
	a.disk.Wrote()
}

// How many audit entries one listing returns, newest first.
const (
	defaultAuditList = 500
	maxAuditList     = 5000
	maxAuditSent     = 2000 // kept well inside one control message
)

// Filter picks entries. Empty fields match anything.
type Filter struct {
	Action   string `json:"action,omitempty"`
	DeviceID string `json:"deviceId,omitempty"`
	Limit    int    `json:"limit,omitempty"` // newest; 0 means 500
}

// List is the newest entries that match, newest first.
func (a *Audit) List(f Filter) ([]Entry, error) {
	if f.Limit <= 0 || f.Limit > maxAuditList {
		f.Limit = defaultAuditList
	}
	data, err := a.Download()
	if err != nil {
		return nil, err
	}
	out := []Entry{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		var e Entry
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			continue // a line cut short by a crash
		}
		if (f.Action == "" || e.Action == f.Action) && (f.DeviceID == "" || e.DeviceID == f.DeviceID) {
			out = append(out, e)
		}
	}
	if n := len(out) - f.Limit; n > 0 {
		out = out[n:]
	}
	slices.Reverse(out)
	return out, sc.Err()
}

// Download is the whole log, oldest first.
func (a *Audit) Download() ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var all []byte
	for _, p := range []string{a.path + ".1", a.path} {
		b, err := os.ReadFile(p)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		all = append(all, b...)
	}
	return all, nil
}
