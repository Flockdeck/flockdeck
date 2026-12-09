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
var ErrLinkInTerminal = errors.New("pairing links are not shown in IDE terminals; run this over SSH or in a console outside the IDE")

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
	// Imported is set while the account is the previous version's.
	Imported bool `json:"imported,omitempty"`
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
	PID         int        `json:"pid,omitempty"` // of the command, for pair
	Fingerprint string     `json:"fingerprint,omitempty"`
	Yes         bool       `json:"yes,omitempty"`
	ID          string     `json:"id,omitempty"`
	Role        proto.Role `json:"role,omitempty"`
	IDs         []string   `json:"ids,omitempty"`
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
}

// ErrNoHost is the answer to a command that only a running host can do.
var ErrNoHost = errors.New("start the host first: flockdeck serve")

// Control does the remote commands, in the running host or, with Remote nil,
// in a command that holds host.lock itself.
type Control struct {
	Store  *Store
	Remote Remote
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
		if q.PID <= 0 || (c.InTerminal != nil && c.InTerminal(q.PID)) {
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
		return r, err
	case "role":
		return r, s.SetRole(q.ID, q.Role, Shell)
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
	}
	return r, errors.New("no such command")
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
