package trust

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/proto"
)

// ErrLinkInTerminal refuses to print a pairing link where a session could read
// it.
var ErrLinkInTerminal = errors.New("pairing links are not shown in Flockdeck's terminals. Run this in a terminal outside Flockdeck or over SSH, or pair from Settings")

// ErrCodeInTerminal refuses a join code there for the same reason: it puts a
// desktop on the account.
var ErrCodeInTerminal = errors.New("join codes are not shown in Flockdeck's terminals. Run this in a terminal outside Flockdeck or over SSH, or make one in Settings")

// ErrEnableInTerminal refuses there an enable that names a relay, a client
// origin or a join code. Each can let in devices whose code nobody here
// compared: the relay, or the account the code is for, adds them by email.
var ErrEnableInTerminal = errors.New("remote access is not pointed at a relay, a client origin or another account from Flockdeck's terminals. Run this in a terminal outside Flockdeck or over SSH, or turn it on in Settings")

// ControlPath is where the running host serves the remote commands.
const ControlPath = "/api/remote/"

// RemoteStatus is the state of the tunnel.
type RemoteStatus struct {
	Enabled      bool   `json:"enabled"`
	Connected    bool   `json:"connected"`
	Relay        string `json:"relay,omitempty"`
	ClientOrigin string `json:"clientOrigin,omitempty"`
	Error        string `json:"error,omitempty"`
	Refused      bool   `json:"refused,omitempty"`
	// Verify is set while a registration waits for the person to verify
	// their email.
	Verify *Verify `json:"verify,omitempty"`
	// Account and Note are filled for the commands that print them.
	Account string `json:"account,omitempty"`
	Note    string `json:"note,omitempty"`
}

// Verify is the page to open and the code to enter while a registration
// waits on an email.
type Verify struct {
	URL       string    `json:"url"`
	MatchCode string    `json:"matchCode"`
	Expires   time.Time `json:"expires"`
}

// EnableOptions is what "remote enable" may be given. An empty field keeps
// what was there.
type EnableOptions struct {
	Relay, ClientOrigin string
	// Join and Invite are used only to register, and are never kept.
	Join, Invite string
}

// Remote turns remote access on and off. The tunnel implements it.
type Remote interface {
	// Enable makes the host identity if there is none and starts dialling. A
	// second call with nothing new changes nothing. The note says when a join
	// code or invite was not needed.
	Enable(ctx context.Context, o EnableOptions) (note string, err error)
	// Disable stops dialling and closes every tunnel.
	Disable(ctx context.Context) error
	Status() RemoteStatus
}

// Accounts is a Remote that can say whose account the machine is on.
type Accounts interface {
	Account(ctx context.Context) (string, error)
}

func (c *Control) status(ctx context.Context, account bool) *RemoteStatus {
	st := RemoteStatus{}
	if c.Remote != nil {
		st = c.Remote.Status()
	}
	// A relay that cannot say leaves the line out.
	if a, ok := c.Remote.(Accounts); ok && account && st.Enabled {
		st.Account, _ = a.Account(ctx)
	}
	return &st
}

// Request is what a remote command sends; each uses the fields it needs.
type Request struct {
	Relay       string     `json:"relay,omitempty"`
	Origin      string     `json:"clientOrigin,omitempty"`
	Join        string     `json:"join,omitempty"`
	Invite      string     `json:"invite,omitempty"`
	PID         int        `json:"pid,omitempty"` // of the command, for pair, join-code, email-pairing on and enable
	Fingerprint string     `json:"fingerprint,omitempty"`
	Yes         bool       `json:"yes,omitempty"`
	ID          string     `json:"id,omitempty"`
	Role        proto.Role `json:"role,omitempty"`
	IDs         []string   `json:"ids,omitempty"`
	// Confirm is what the person typed to delete the account.
	Confirm string `json:"confirm,omitempty"`
	// EmailPairing is "on" or "off" to set it, or "" to ask.
	EmailPairing string `json:"emailPairing,omitempty"`
}

// Reply is the answer to a remote command.
type Reply struct {
	Error   string        `json:"error,omitempty"`
	Status  *RemoteStatus `json:"status,omitempty"`
	Link    *Link         `json:"link,omitempty"`
	Pending []Pending     `json:"pending,omitempty"`
	Devices []Info        `json:"devices,omitempty"`
	Revoked *Revoked      `json:"revoked,omitempty"`
	Notices []Notice      `json:"notices,omitempty"`
	// Desktops answers desktops, and remove without Yes with what it would
	// remove. Left is set when remove took this computer off the account.
	Desktops []Desktop `json:"desktops,omitempty"`
	Left     bool      `json:"left,omitempty"`
	// Deletable answers delete-account without Yes with what it would
	// remove, and Deleted with Yes how many desktops went.
	Deletable *Deletable `json:"deletable,omitempty"`
	Deleted   int        `json:"deleted,omitempty"`
	JoinCode  *JoinCode  `json:"joinCode,omitempty"`
	// EmailPairing answers email-pairing with the setting as it now is.
	EmailPairing *bool `json:"emailPairing,omitempty"`
}

// Deletable is the relay account the commands would delete. Email is masked.
type Deletable struct {
	Email    string `json:"email,omitempty"`
	Plan     string `json:"plan,omitempty"`
	Desktops int    `json:"desktops"`
}

// Desktop is a computer on the relay account, as the commands show it.
type Desktop struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Online   bool      `json:"online,omitempty"`
	Self     bool      `json:"self,omitempty"`
	LastSeen time.Time `json:"lastSeen,omitzero"`
}

// Desktops is the account's desktops as the commands need them.
type Desktops interface {
	Desktops(ctx context.Context) ([]Desktop, error)
	// Find names the desktop ref is the id or name of, and this computer for "".
	Find(ctx context.Context, ref string) (Desktop, error)
	// Remove takes the desktop id off the account; left is set when it was
	// this computer.
	Remove(ctx context.Context, id string) (left bool, err error)
	// Deletable is what deleting the account would remove, or why it cannot be.
	Deletable(ctx context.Context) (Deletable, error)
	// DeleteAccount deletes the account once confirm is what was typed.
	DeleteAccount(ctx context.Context, confirm string) (desktops int, err error)
	// JoinCode makes a one-time code that puts another desktop on the account.
	JoinCode(ctx context.Context) (code string, expires time.Time, err error)
}

// JoinCode is a one-time code for another desktop, and when it expires.
type JoinCode struct {
	Code    string    `json:"code"`
	Expires time.Time `json:"expires"`
}

// ErrNoHost is the answer to a command that only a running host can do.
var ErrNoHost = errors.New("start Flockdeck first: flockdeck serve")

// Control does the remote commands, in the running host or, with Remote nil,
// in a command that holds host.lock itself.
type Control struct {
	Store  *Store
	Remote Remote
	// Desktops is nil in a command, which has no relay connection.
	Desktops Desktops
	// Identity loads the host's identity; it must not make one.
	Identity func() (*secure.Identity, error)
	// InTerminal reports whether the process descends from one of the host's
	// terminals.
	InTerminal func(pid int) bool
}

func (c *Control) hostKeys() (secure.PublicKeys, error) {
	id, err := c.Identity()
	if err != nil {
		return secure.PublicKeys{}, errors.New("this machine has no usable identity; run flockdeck remote enable")
	}
	return id.Public(), nil
}

// Do runs one command. An error with a Reply that has a Revoked means the
// revoke happened and was not saved.
func (c *Control) Do(ctx context.Context, op string, q Request) (Reply, error) {
	var r Reply
	s := c.Store
	switch op {
	case "status":
		r.Status = c.status(ctx, true)
		return r, s.Err()
	case "enable":
		if c.Remote == nil {
			return r, ErrNoHost
		}
		if (q.Relay != "" || q.Origin != "" || q.Join != "") && c.inTerminal(q.PID) {
			s.audit.Repeated(Entry{DeviceID: Shell, Action: ActionRefused, Target: ActionEnable, Outcome: "ide_terminal"})
			return r, ErrEnableInTerminal
		}
		note, err := c.Remote.Enable(ctx, EnableOptions{Relay: q.Relay, ClientOrigin: q.Origin, Join: q.Join, Invite: q.Invite})
		if err != nil {
			return r, err
		}
		s.audit.Write(Entry{DeviceID: Shell, Action: ActionEnable, Outcome: OutcomeOK})
		r.Status = c.status(ctx, true)
		r.Status.Note = note
		return r, nil
	case "disable":
		if c.Remote == nil {
			return r, ErrNoHost
		}
		// The routes go while the relay can still be told.
		s.Disconnect(ctx)
		if err := c.Remote.Disable(ctx); err != nil {
			return r, err
		}
		s.audit.Write(Entry{DeviceID: Shell, Action: ActionDisable, Outcome: OutcomeOK})
		return r, nil
	case "pair":
		if c.Remote == nil {
			return r, ErrNoHost
		}
		if c.inTerminal(q.PID) {
			s.audit.Repeated(Entry{DeviceID: Shell, Action: ActionRefused, Target: ActionPairLink, Outcome: "ide_terminal"})
			return r, ErrLinkInTerminal
		}
		st := c.Remote.Status()
		if !st.Enabled {
			return r, errors.New("remote access is off; run flockdeck remote enable")
		}
		id, err := c.Identity()
		if err != nil {
			return r, err
		}
		link, err := s.StartPairing(ctx, st.ClientOrigin, id.Fingerprint(), Shell)
		r.Link = &link
		return r, err
	case "pending":
		keys, err := c.hostKeys()
		if err != nil {
			return r, err
		}
		r.Pending, err = s.PendingDevices(keys)
		return r, err
	case "verify":
		info, err := s.Verify(ctx, q.Fingerprint, q.Yes, Shell)
		r.Devices = []Info{info}
		return r, err
	case "list":
		var err error
		r.Devices, err = s.List()
		// With the codes, for role to compare a device paired by email's.
		if keys, kerr := c.hostKeys(); err == nil && kerr == nil {
			for i := range r.Devices {
				code := secure.SafetyCode(keys, r.Devices[i].code)
				r.Devices[i].SafetyCode = code[:]
			}
		}
		return r, err
	case "role":
		return r, s.SetRole(q.ID, q.Role, Shell, q.Fingerprint)
	case "email-pairing":
		var err error
		switch q.EmailPairing {
		case "on":
			if c.inTerminal(q.PID) {
				s.audit.Repeated(Entry{DeviceID: Shell, Action: ActionRefused, Target: ActionEmailPairing, Outcome: "ide_terminal"})
				return r, ErrEmailOnInTerminal
			}
			err = s.SetEmailPairing(true, Shell)
		case "off":
			err = s.SetEmailPairing(false, Shell)
		case "":
		default:
			return r, errors.New(`email pairing is "on" or "off"`)
		}
		on := s.EmailPairing()
		r.EmailPairing = &on
		return r, err
	case "revoke":
		res, err := s.Revoke(q.ID, Shell)
		if len(res.Removed) > 0 {
			r.Revoked = &res
		}
		return r, err
	case "notices":
		for _, n := range s.Notices() {
			if !n.Seen {
				r.Notices = append(r.Notices, n)
			}
		}
		return r, s.Err()
	case "seen":
		return r, s.SeeNotices(q.IDs)
	case "desktops", "remove", "delete-account", "join-code":
		if c.Desktops == nil {
			return r, ErrNoHost
		}
		if op == "join-code" && c.inTerminal(q.PID) {
			return r, ErrCodeInTerminal
		}
		return c.desktops(Local(ctx), op, q)
	}
	return r, errors.New("no such command")
}

// inTerminal reports whether a command whose process is pid runs in one of
// the IDE's terminals, or did not say which process it is.
func (c *Control) inTerminal(pid int) bool {
	return pid <= 0 || c.InTerminal != nil && c.InTerminal(pid)
}

// Handler serves Do to the commands. They present the token of host.json; a
// browser, which sends an Origin, is refused whatever it presents.
func (c *Control) Handler(token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Origin") != "" || !api.HasBearer(req, token) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var q Request
		if req.Method != http.MethodPost || json.NewDecoder(http.MaxBytesReader(w, req.Body, 64<<10)).Decode(&q) != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		// A command that is interrupted does not leave a revoke half told.
		r, err := c.Do(context.WithoutCancel(req.Context()), strings.TrimPrefix(req.URL.Path, ControlPath), q)
		if err != nil {
			r.Error = err.Error()
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(r)
	})
}

// desktops does the account's desktop commands, as this computer.
func (c *Control) desktops(ctx context.Context, op string, q Request) (Reply, error) {
	var r Reply
	var err error
	switch {
	case op == "desktops":
		r.Desktops, err = c.Desktops.Desktops(ctx)
	case op == "join-code":
		var j JoinCode
		j.Code, j.Expires, err = c.Desktops.JoinCode(ctx)
		if err == nil {
			r.JoinCode = &j
		}
	case op == "delete-account" && !q.Yes:
		var d Deletable
		d, err = c.Desktops.Deletable(ctx)
		r.Deletable = &d
	case op == "delete-account":
		r.Deleted, err = c.Desktops.DeleteAccount(ctx, q.Confirm)
	case !q.Yes:
		var d Desktop
		d, err = c.Desktops.Find(ctx, q.ID)
		r.Desktops = []Desktop{d}
	default:
		r.Left, err = c.Desktops.Remove(ctx, q.ID)
	}
	return r, err
}
