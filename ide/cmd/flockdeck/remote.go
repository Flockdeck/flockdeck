package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

Remote access:
  enable [--relay <url>] [--client-origin <url>]
                             turn remote access on; a join code or invite is
                             read from FLOCKDECK_REMOTE_JOIN or
                             FLOCKDECK_REMOTE_INVITE
  disable                    turn it off; paired devices are kept
  status                     say whether it is on, and show the remote page
                             to open on a phone

Devices:
  pair                       show a one-time link and QR code that pairs one
                             device
  verify [<device>]          compare a new device's safety code, and verify it
                             as Watch or refuse it
  role <device> owner|watch  make a device an Owner, or Watch
  revoke <device>            revoke a device, and choose which of those it
                             added to revoke too
  list                       list the paired devices
  notices [--seen]           list recent device changes
  email-pairing [on|off]     say or set whether a device can pair by an
                             emailed link, as Watch; on by default

Account:
  desktops                   list the desktops on the relay account
  remove [<desktop>]         remove a desktop from the account, this one if
                             none is named; what it added stays
  join-code                  make a one-time code that adds another desktop to
                             this account
  delete-account             delete the relay account and remove every desktop
                             from it; cancel a subscription first

A <device> or <desktop> is its name or its id, as list and desktops show.
verify and delete-account ask questions, so they need a terminal.

` + exitCodesText + `
`

// remoteFlagsUsage is the help of a remote command that has flags.
func remoteFlagsUsage(op string) string {
	return map[string]string{
		"enable":  "usage: flockdeck remote enable [--relay <url>] [--client-origin <url>]\n\nTurns remote access on. The flags are for a relay you host yourself.\n",
		"notices": "usage: flockdeck remote notices [--seen]\n\nLists the devices paired, verified or made Owner that you have not seen.\n",
	}[op]
}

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
		return exitUsage
	}
	if args[0] == "help" || args[0] == "-h" || args[0] == "-help" || args[0] == "--help" {
		fmt.Fprint(stdout, remoteUsage)
		return exitOK
	}
	if stdin == nil {
		stdin = strings.NewReader("")
	}
	op, rest := args[0], args[1:]
	set := flags("remote "+op, remoteFlagsUsage(op), stderr)
	var relay, origin *string
	var seen *bool
	switch op {
	case "enable":
		relay = set.String("relay", "", "the relay's `url`, when you host your own")
		origin = set.String("client-origin", "", "the `url` the remote page is served from, when you host your own")
	case "notices":
		seen = set.Bool("seen", false, "mark the notices shown as seen")
	case "disable", "status", "pair", "verify", "role", "revoke", "list", "desktops", "remove", "delete-account", "join-code", "email-pairing":
		set.Usage = func() { fmt.Fprint(set.Output(), remoteUsage) }
	default:
		fmt.Fprintf(stderr, "flockdeck: there is no remote command %q. Run flockdeck remote -h for the list.\n", op)
		return exitUsage
	}
	if wantsHelp(rest) {
		set.SetOutput(stdout)
		set.Usage()
		return exitOK
	}
	if err := set.Parse(rest); err != nil {
		return exitUsage
	}
	rest = set.Args()
	most := map[string]int{"verify": 1, "role": 2, "revoke": 1, "remove": 1, "email-pairing": 1}[op]
	switch {
	case op == "role" && len(rest) != 2:
		return usageError(stderr, "remote", "role takes a device and a role: flockdeck remote role <device> owner|watch")
	case len(rest) > most:
		return usageError(stderr, "remote", fmt.Sprintf("%s takes no argument %q", op, rest[most]))
	}
	fail := func(err error) int { return sayError(stderr, err) }

	seenSet := op == "notices" && *seen
	// An enable that names a relay, a client origin or a join code can let in
	// devices whose code nobody here compared.
	join := os.Getenv("FLOCKDECK_REMOTE_JOIN")
	pointed := op == "enable" && (*relay != "" || *origin != "" || join != "")
	emailOn := op == "email-pairing" && len(rest) == 1 && strings.EqualFold(rest[0], "on")
	if err := refuseHere(op, seenSet, pointed, emailOn); err != nil {
		return fail(err)
	}
	terminal := isTerminal(stdin)
	if (op == "verify" || op == "delete-account") && !terminal {
		return fail(fmt.Errorf("remote %s asks you a question, so it needs a terminal, not a pipe or a script. Run it in a terminal", op))
	}

	do, release, err := reach()
	if err != nil {
		return fail(err)
	}
	defer release()
	c := &remoteCmd{in: bufio.NewReader(stdin), terminal: terminal, qr: showsQR(stdout), out: stdout, do: do}
	q := trust.Request{}
	if op == "enable" {
		q = trust.Request{Relay: *relay, Origin: *origin, PID: os.Getpid(),
			Join: join, Invite: os.Getenv("FLOCKDECK_REMOTE_INVITE")}
	}
	if err := c.run(ctx, op, rest, q, seenSet); err != nil {
		return fail(err)
	}
	return 0
}

// refuseHere keeps the commands that grant access out of Claude Code and the
// pairing link out of IDE terminals. This stops accidents. It is not a security
// boundary (ide/docs/channel.md, section 6.5). grants is set for a flag that
// makes an otherwise harmless command grant something. pointed (an enable that
// names a relay, a client origin or a join code) and emailOn grant too, and
// let devices in without a code compared, which IDE terminals are kept from as
// the pairing link is. The host refuses those again, by process.
func refuseHere(op string, grants, pointed, emailOn bool) error {
	switch op {
	case "pair", "verify", "role", "remove", "delete-account", "join-code":
		grants = true
	}
	if grants || pointed || emailOn {
		for _, name := range claudeMarkers {
			if os.Getenv(name) != "" {
				return fmt.Errorf("remote %s does not run inside Claude Code (%s is set), so that a session cannot grant access. Run it in a terminal of your own", op, name)
			}
		}
	}
	if os.Getenv(term.Marker) != "" {
		switch {
		case op == "pair":
			return trust.ErrLinkInTerminal
		case emailOn:
			return trust.ErrEmailOnInTerminal
		case pointed:
			return trust.ErrEnableInTerminal
		}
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
	case "join-code":
		return c.joinCode(ctx)
	case "email-pairing":
		return c.emailPairing(ctx, strings.ToLower(strings.Join(rest, "")))
	}
	return nil
}

// emailPairing shows the email pairing setting, or sets it to to.
func (c *remoteCmd) emailPairing(ctx context.Context, to string) error {
	if to != "" && to != "on" && to != "off" {
		return fmt.Errorf("email-pairing takes on or off, not %q", to)
	}
	r, err := c.do(ctx, "email-pairing", trust.Request{EmailPairing: to, PID: os.Getpid()})
	if err != nil {
		return err
	}
	if r.EmailPairing != nil && *r.EmailPairing {
		fmt.Fprintln(c.out, "Pairing by email is on. A device can pair with this desktop, as Watch, by a link emailed to the account's address.")
	} else {
		fmt.Fprintln(c.out, "Pairing by email is off. Devices pair with this desktop by the link from flockdeck remote pair.")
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
			return nil, nil, errors.New("Flockdeck is starting or stopping. Try again in a moment")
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
			return r, errors.New("the running host did not answer. Run flockdeck doctor to check it")
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return r, fmt.Errorf("the running host refused the command (%s). Run flockdeck doctor to check it", res.Status)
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
		fmt.Fprintln(c.out, "Remote access is off, or Flockdeck is not running. To turn it on: flockdeck remote enable")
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
		fmt.Fprintln(c.out, "The relay refused this desktop. Run flockdeck remote disable, then flockdeck remote enable.")
	}
	// Where a phone opens the remote client, before it pairs.
	if st.ClientOrigin != "" {
		fmt.Fprintln(c.out)
		c.showQR(st.ClientOrigin)
		fmt.Fprintf(c.out, "Scan to open the remote page on your phone, or open %s there. This only opens the page: to pair the phone, run flockdeck remote pair.\n", st.ClientOrigin)
	}
}

// showQR draws text as a QR code when the output is a screen. The text is
// always printed beside it, so nothing is lost if it will not fit in a code.
func (c *remoteCmd) showQR(text string) {
	if !c.qr {
		return
	}
	if code, err := drawQR(text); err == nil {
		fmt.Fprint(c.out, code)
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
	c.showQR(r.Link.URL)
	fmt.Fprintf(c.out, "Scan the code, or open this link, on your phone or laptop. It works once and expires in 10 minutes.\n\n%s\n\nThen run flockdeck remote verify to compare its safety code.\n", r.Link.URL)
	return nil
}

// joinCode makes a code for another desktop and says how to use it. A
// desktop cannot scan, so the QR code is the code as text, for a phone to
// carry it there.
func (c *remoteCmd) joinCode(ctx context.Context) error {
	r, err := c.do(ctx, "join-code", trust.Request{PID: os.Getpid()})
	if err != nil {
		return err
	}
	if r.JoinCode == nil {
		return errors.New("Flockdeck made no join code. Run flockdeck remote join-code again")
	}
	j := r.JoinCode
	fmt.Fprintf(c.out, "Join code %s. It works once and expires at %s.\n\n", j.Code, j.Expires.Local().Format("15:04"))
	c.showQR(j.Code)
	fmt.Fprintf(c.out, "On the other desktop, run:\n\n  %s\n\nor enter the code in Settings > Remote and account before turning remote access on.\n", joinCommand(j.Code))
	return nil
}

// joinCommand is the command that puts another desktop on the account with code.
func joinCommand(code string) string {
	return "FLOCKDECK_REMOTE_JOIN=" + code + " flockdeck remote enable"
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
			return fmt.Errorf("%w. Pair one first: flockdeck remote pair", trust.ErrNoPending)
		}
		for _, p := range r.Pending {
			fmt.Fprintf(c.out, "waiting: %q (%s)\n", p.Name, p.ID)
		}
		return errors.New("more than one device is waiting. Say which: flockdeck remote verify <device>")
	}
	p := found[0]
	fmt.Fprintf(c.out, "%q, paired %s (%s ago)\nSafety code\n", p.Name, p.AddedAt.Local().Format("15:04:05"), time.Since(p.AddedAt).Round(time.Second))
	c.code(p.SafetyCode)
	yes := c.yes("Does the device show the same code?")
	if _, err := c.do(ctx, "verify", trust.Request{Fingerprint: p.Fingerprint, Yes: yes}); err != nil {
		return err
	}
	if !yes {
		return fmt.Errorf("%s was refused and removed. If it was yours, pair it again with flockdeck remote pair", p.Name)
	}
	fmt.Fprintf(c.out, "%s is verified, as Watch: it can see your sessions. To make it an Owner: flockdeck remote role %q owner\n", p.Name, p.Name)
	return nil
}
