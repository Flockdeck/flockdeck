package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/internal/state"
	"github.com/jmwri/flockdeck/ide/internal/term"
	"github.com/jmwri/flockdeck/ide/internal/trust"
	"github.com/jmwri/flockdeck/ide/proto"
)

const remoteUsage = `usage: flockdeck remote <command>

  enable [--relay URL] [--client-origin URL]
                                turn remote access on; a join code or invite
                                is read from FLOCKDECK_REMOTE_JOIN or
                                FLOCKDECK_REMOTE_INVITE
  disable                       turn it off; paired devices are kept
  status
  pair                          show a link that pairs one device
  verify [device]               compare the safety code and answer
  role <device> <owner|watch>
  revoke <device>               remove a device and those it added
  list                          the paired devices
  notices [--seen]              recent device changes; --seen marks them read
  desktops                      the computers on the relay account
  remove [desktop]              take a desktop off the account, or this
                                computer if none is named; what it added stays
  delete-account                delete the relay account and take every
                                desktop off it; cancel a subscription first
`

// claudeMarkers are set in the environment Claude Code gives what it runs.
var claudeMarkers = []string{"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT"}

// isTerminal is a variable for tests.
var isTerminal = func(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && terminalFile(f)
}

type remoteCmd struct {
	in       *bufio.Reader
	terminal bool
	qr       bool // the output is a screen
	out      io.Writer
	do       func(ctx context.Context, op string, q trust.Request) (trust.Reply, error)
}

func remote(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, remoteUsage)
		return 2
	}
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	op, rest := args[0], args[1:]
	set := flag.NewFlagSet("remote "+op, flag.ContinueOnError)
	set.SetOutput(stderr)
	var relay, origin *string
	var seen *bool
	switch op {
	case "enable":
		relay = set.String("relay", "", "relay URL, for your own hosting")
		origin = set.String("client-origin", "", "where the browser client is hosted, for your own hosting")
	case "notices":
		seen = set.Bool("seen", false, "acknowledge them")
	case "disable", "status", "pair", "verify", "role", "revoke", "list", "desktops", "remove", "delete-account":
	default:
		fmt.Fprintf(stderr, "flockdeck: unknown remote command %q\n%s", op, remoteUsage)
		return 2
	}
	if err := set.Parse(rest); err != nil {
		return 2
	}
	rest = set.Args()
	most := map[string]int{"verify": 1, "role": 2, "revoke": 1, "remove": 1}[op]
	if len(rest) > most || (op == "role" && len(rest) != 2) {
		fmt.Fprint(stderr, remoteUsage)
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "flockdeck:", err)
		return 1
	}

	seenSet := op == "notices" && *seen
	originSet := op == "enable" && *origin != ""
	if err := refuseHere(op, seenSet || originSet); err != nil {
		return fail(err)
	}
	terminal := isTerminal(stdin)
	if (op == "verify" || op == "delete-account") && !terminal {
		return fail(fmt.Errorf("%s needs an interactive terminal", op))
	}

	do, release, err := reach()
	if err != nil {
		return fail(err)
	}
	defer release()
	c := &remoteCmd{in: bufio.NewReader(stdin), terminal: terminal, qr: showsQR(stdout), out: stdout, do: do}
	q := trust.Request{}
	if op == "enable" {
		q = trust.Request{Relay: *relay, Origin: *origin,
			Join: os.Getenv("FLOCKDECK_REMOTE_JOIN"), Invite: os.Getenv("FLOCKDECK_REMOTE_INVITE")}
	}
	if err := c.run(ctx, op, rest, q, seenSet); err != nil {
		return fail(err)
	}
	return 0
}

// refuseHere keeps the commands that grant access out of Claude Code and the
// pairing link out of IDE terminals. This stops accidents. It is not a security
// boundary (ide/docs/channel.md, section 6.5). grants is set for a flag that
// makes an otherwise harmless command grant something.
func refuseHere(op string, grants bool) error {
	if op == "pair" || op == "verify" || op == "role" || op == "remove" || op == "delete-account" || grants {
		for _, name := range claudeMarkers {
			if os.Getenv(name) != "" {
				return fmt.Errorf("remote %s cannot be run inside Claude Code (%s is set)", op, name)
			}
		}
	}
	if op == "pair" && os.Getenv(term.Marker) != "" {
		return trust.ErrLinkInTerminal
	}
	return nil
}

// run does one remote command. q is what enable sends, and seen is notices'
// --seen.
func (c *remoteCmd) run(ctx context.Context, op string, rest []string, q trust.Request, seen bool) error {
	switch op {
	case "enable":
		r, err := c.do(ctx, op, q)
		if err == nil && r.Status != nil && r.Status.Verify != nil {
			r.Status, err = c.verifyEmail(ctx, r.Status, 2*time.Second)
		}
		if err == nil {
			c.status(c.settled(ctx, r.Status, 250*time.Millisecond))
		}
		return err
	case "disable":
		_, err := c.do(ctx, op, q)
		if err == nil {
			fmt.Fprintln(c.out, "Remote access is off. Paired devices are kept.")
		}
		return err
	case "status":
		r, err := c.do(ctx, op, q)
		if err == nil {
			c.status(r.Status)
		}
		return err
	case "pair":
		return c.pair(ctx)
	case "verify":
		return c.verify(ctx, strings.Join(rest, ""))
	case "role":
		return c.role(ctx, rest[0], proto.Role(strings.ToLower(rest[1])))
	case "revoke":
		return c.revoke(ctx, strings.Join(rest, ""))
	case "list":
		devices, err := c.devices(ctx)
		if err == nil {
			c.list(devices)
		}
		return err
	case "notices":
		return c.notices(ctx, seen)
	case "desktops":
		return c.desktops(ctx)
	case "remove":
		return c.removeDesktop(ctx, strings.Join(rest, ""))
	case "delete-account":
		return c.deleteAccount(ctx)
	}
	return nil
}

// reach finds who does the commands: the running host through its local API,
// or, with none running, this process holding host.lock throughout.
func reach() (func(context.Context, string, trust.Request) (trust.Reply, error), func(), error) {
	dir, err := state.Dir()
	if err != nil {
		return nil, nil, err
	}
	unlock, err := state.LockHost(dir)
	if errors.Is(err, state.ErrHostRunning) {
		info, err := state.ReadHost(dir)
		if err != nil {
			return nil, nil, fmt.Errorf("the host is starting or stopping; try again (%w)", err)
		}
		return overHTTP(info), func() {}, nil
	}
	if err != nil {
		return nil, nil, err
	}
	store := trust.Open(trust.Options{Dir: dir, Log: log.New(io.Discard, "", 0)})
	control := &trust.Control{Store: store, Identity: func() (*secure.Identity, error) { return secure.LoadHostIdentity(dir) }}
	return control.Do, func() { store.Close(); unlock() }, nil
}

func overHTTP(info state.HostInfo) func(context.Context, string, trust.Request) (trust.Reply, error) {
	// No proxy: the token goes to this computer and nowhere else.
	client := &http.Client{Timeout: time.Minute, Transport: &http.Transport{Proxy: nil},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(ctx context.Context, op string, q trust.Request) (trust.Reply, error) {
		var r trust.Reply
		body, err := json.Marshal(q)
		if err != nil {
			return r, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+info.Addr+trust.ControlPath+op, bytes.NewReader(body))
		if err != nil {
			return r, err
		}
		req.Header.Set("Authorization", "Bearer "+info.Token)
		res, err := client.Do(req)
		if err != nil {
			return r, fmt.Errorf("the running host did not answer: %w", err)
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return r, fmt.Errorf("the running host refused the command: %s", res.Status)
		}
		if err := json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&r); err != nil {
			return r, err
		}
		if r.Error != "" {
			return r, errors.New(r.Error)
		}
		return r, nil
	}
}

func (c *remoteCmd) status(st *trust.RemoteStatus) {
	if st == nil || !st.Enabled {
		fmt.Fprintln(c.out, "Remote access is off, or the host is not running.")
		if st != nil && st.Error != "" {
			fmt.Fprintln(c.out, st.Error)
		}
		return
	}
	connected := "not connected"
	if st.Connected {
		connected = "connected"
	}
	fmt.Fprintf(c.out, "Remote access is on, %s to %s\n", connected, st.Relay)
	if st.Account != "" {
		fmt.Fprintf(c.out, "account: %s\n", st.Account)
	}
	if st.Note != "" {
		fmt.Fprintln(c.out, st.Note)
	}
	if st.Error != "" {
		fmt.Fprintln(c.out, st.Error)
	}
	if st.Refused {
		fmt.Fprintln(c.out, "The relay refused this machine. Run: flockdeck remote disable, then flockdeck remote enable")
	}
}

// verifyEmail is the wait for a relay that makes an account only for a
// verified email. The address is typed on the relay's page, in a browser,
// and never here. Interrupting the command cancels the registration.
func (c *remoteCmd) verifyEmail(ctx context.Context, st *trust.RemoteStatus, step time.Duration) (*trust.RemoteStatus, error) {
	v := st.Verify
	fmt.Fprintf(c.out, "This relay needs a verified email address to create an account.\n\n"+
		"  1. Open %s and enter your email address.\n"+
		"  2. Open the link the relay emails you.\n"+
		"  3. Enter this confirmation code on the page that opens: %s\n\n"+
		"Waiting until %s. Press Ctrl+C to cancel.\n", v.URL, v.MatchCode, v.Expires.Local().Format("15:04"))
	for {
		select {
		case <-ctx.Done():
			// The command is ending, so the cancel cannot wait on the same context.
			cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			_, _ = c.do(cctx, "disable", trust.Request{})
			cancel()
			return nil, errors.New("cancelled; nothing was registered")
		case <-time.After(step):
		}
		r, err := c.do(ctx, "status", trust.Request{})
		if err != nil {
			return nil, err
		}
		if r.Status == nil || r.Status.Verify != nil {
			continue
		}
		if !r.Status.Enabled {
			msg := "the registration ended without an account"
			if r.Status.Error != "" {
				msg = r.Status.Error
			}
			return nil, errors.New(msg)
		}
		fmt.Fprintln(c.out, "Email verified.")
		return r.Status, nil
	}
}

// settled waits up to twenty steps for the running host's first dial to end,
// either way.
func (c *remoteCmd) settled(ctx context.Context, st *trust.RemoteStatus, step time.Duration) *trust.RemoteStatus {
	for i := 0; i < 20 && st != nil && st.Enabled && !st.Connected && st.Error == ""; i++ {
		select {
		case <-ctx.Done():
			return st
		case <-time.After(step):
		}
		r, err := c.do(ctx, "status", trust.Request{})
		// With no host running, nothing will dial.
		if err != nil || r.Status == nil || !r.Status.Enabled {
			return st
		}
		// The account comes with the enable and may not with every status.
		if r.Status.Account == "" {
			r.Status.Account = st.Account
		}
		r.Status.Note = st.Note
		st = r.Status
	}
	return st
}

func (c *remoteCmd) pair(ctx context.Context) error {
	r, err := c.do(ctx, "pair", trust.Request{PID: os.Getpid()})
	if err != nil {
		return err
	}
	if c.qr {
		// The link alone still works if it will not fit in a code.
		if code, err := drawQR(r.Link.URL); err == nil {
			fmt.Fprint(c.out, code)
		}
	}
	fmt.Fprintf(c.out, "Open this on your phone or laptop. It works once and expires in 10 minutes.\n\n%s\n\nThen run: flockdeck remote verify\n", r.Link.URL)
	return nil
}

// yes asks and takes only y. The default, and a closed input, is no.
func (c *remoteCmd) yes(question string) bool {
	fmt.Fprintf(c.out, "%s [y/N] ", question)
	line, _ := c.in.ReadString('\n')
	return strings.EqualFold(strings.TrimSpace(line), "y")
}

func (c *remoteCmd) code(code [8]string) {
	fmt.Fprintf(c.out, "  %s\n  %s\n", strings.Join(code[:4], " "), strings.Join(code[4:], " "))
}

func (c *remoteCmd) verify(ctx context.Context, name string) error {
	r, err := c.do(ctx, "pending", trust.Request{})
	if err != nil {
		return err
	}
	var found []trust.Pending
	for _, p := range r.Pending {
		if name == "" || p.ID == name || strings.EqualFold(p.Name, name) {
			found = append(found, p)
		}
	}
	// It never guesses.
	if len(found) != 1 {
		if len(r.Pending) == 0 {
			return trust.ErrNoPending
		}
		for _, p := range r.Pending {
			fmt.Fprintf(c.out, "waiting: %q (%s)\n", p.Name, p.ID)
		}
		return errors.New("say which device, by name or id")
	}
	p := found[0]
	fmt.Fprintf(c.out, "%q, paired %s (%s ago)\nSafety code\n", p.Name, p.AddedAt.Local().Format("15:04:05"), time.Since(p.AddedAt).Round(time.Second))
	c.code(p.SafetyCode)
	yes := c.yes("Does the device show the same code?")
	if _, err := c.do(ctx, "verify", trust.Request{Fingerprint: p.Fingerprint, Yes: yes}); err != nil {
		return err
	}
	if !yes {
		return fmt.Errorf("%s was refused and removed", p.Name)
	}
	fmt.Fprintf(c.out, "%s verified\nIt can watch. To let it act: flockdeck remote role %q owner\n", p.Name, p.Name)
	return nil
}

func (c *remoteCmd) devices(ctx context.Context) ([]trust.Info, error) {
	r, err := c.do(ctx, "list", trust.Request{})
	return r.Devices, err
}

func roleName(r proto.Role) string {
	if r == proto.RoleOwner {
		return "Owner"
	}
	return "Watch"
}

func (c *remoteCmd) list(devices []trust.Info) {
	if len(devices) == 0 {
		fmt.Fprintln(c.out, "No paired devices.")
	}
	for _, d := range devices {
		state := roleName(d.Role)
		if d.Pending {
			state = "not verified"
		}
		seen := d.LastSeen
		if seen == "" {
			seen = "never"
		}
		fmt.Fprintf(c.out, "%s  %q  %s  added %s  last seen %s\n", d.ID, d.Name, state, d.AddedAt.Local().Format("2 Jan 15:04"), seen)
	}
}

// find names one device, by id or by name.
func (c *remoteCmd) find(ctx context.Context, name string) (trust.Info, error) {
	devices, err := c.devices(ctx)
	if err != nil {
		return trust.Info{}, err
	}
	for _, d := range devices {
		if name != "" && (d.ID == name || strings.EqualFold(d.Name, name)) {
			return d, nil
		}
	}
	c.list(devices)
	return trust.Info{}, errors.New("say which device, by name or id")
}

func (c *remoteCmd) role(ctx context.Context, name string, role proto.Role) error {
	if role != proto.RoleOwner && role != proto.RoleWatch {
		return errors.New("the role must be owner or watch")
	}
	d, err := c.find(ctx, name)
	if err != nil {
		return err
	}
	if _, err := c.do(ctx, "role", trust.Request{ID: d.ID, Role: role}); err != nil {
		return err
	}
	fmt.Fprintf(c.out, "%s: %s\n", d.Name, roleName(role))
	return nil
}

func (c *remoteCmd) revoke(ctx context.Context, name string) error {
	d, err := c.find(ctx, name)
	if err != nil {
		return err
	}
	others, err := c.revokeOne(ctx, d)
	if err != nil {
		return err
	}
	if len(others) > 0 {
		fmt.Fprintf(c.out, "\nAdded, verified or made Owner since %s first connected:\n", d.Name)
		c.list(others)
		if !c.terminal {
			fmt.Fprintln(c.out, "Revoke any you do not trust with: flockdeck remote revoke <device>")
		}
		for _, o := range others {
			if !c.terminal || !c.yes(fmt.Sprintf("Revoke %q too?", o.Name)) {
				continue
			}
			// An earlier one may have taken it with it.
			now, err := c.devices(ctx)
			if err != nil {
				return err
			}
			for _, still := range now {
				if still.ID == o.ID {
					if _, err := c.revokeOne(ctx, still); err != nil {
						return err
					}
				}
			}
		}
	}
	fmt.Fprintln(c.out, "\n"+trust.RevokeWarning)
	return nil
}

func (c *remoteCmd) revokeOne(ctx context.Context, d trust.Info) ([]trust.Info, error) {
	r, err := c.do(ctx, "revoke", trust.Request{ID: d.ID})
	if r.Revoked == nil {
		return nil, err
	}
	for _, x := range r.Revoked.Removed {
		fmt.Fprintf(c.out, "Revoked %q\n", x.Name)
	}
	return r.Revoked.Others, err
}

func noticeText(n trust.Notice, names map[string]string) string {
	by := n.By
	if name := names[by]; name != "" {
		by = name
	}
	what := map[string]string{
		trust.NoticePending:  "paired and is waiting",
		trust.NoticeVerified: "was verified",
		trust.NoticeRole:     "was made an Owner",
	}[n.Kind]
	return fmt.Sprintf("%s: %q %s (by %s)", n.At.Local().Format("2 Jan 15:04"), n.Device, what, by)
}

func (c *remoteCmd) notices(ctx context.Context, seen bool) error {
	r, err := c.do(ctx, "notices", trust.Request{})
	if err != nil {
		return err
	}
	devices, err := c.devices(ctx)
	if err != nil {
		return err
	}
	names := map[string]string{}
	for _, d := range devices {
		names[d.ID] = d.Name
	}
	var ids []string
	for _, n := range r.Notices {
		fmt.Fprintln(c.out, noticeText(n, names))
		ids = append(ids, n.ID)
	}
	if len(ids) == 0 {
		fmt.Fprintln(c.out, "No new notices.")
		return nil
	}
	if !seen {
		return nil
	}
	// Only those just shown.
	_, err = c.do(ctx, "seen", trust.Request{IDs: ids})
	return err
}
