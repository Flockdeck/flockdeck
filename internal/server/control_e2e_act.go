package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/jmwri/flockdeck/internal/remote"
)

// What /ws/control-e2e may do that a relay window otherwise may not. Everything
// here is keyed on controlClient.enc, which only handleControlE2E sets, and
// never on deskOrigin or page: the plain socket's headers are the relay's to
// write.
//
// A lifted command runs only if all of these hold:
//
//   - the device is full;
//   - the desk key the socket handshook with is still the one the roster lists,
//     and is marked verified here;
//   - Control agents is on for the device's usual key, which is still marked
//     verified, as for the phone;
//   - it carries a challenge this socket was given in the last
//     actChallengeLife, not used before.
//
// The roster lookups made for it are fresh ones: a relay that cannot be asked is
// a no. The rights are looked at again where the act is done (mayStillAct).
//
// Browsing the machine, and a command that names a folder outside the known
// projects (refuseRemotePaths, browse), need the same rights and no challenge.
//
// The challenge bounds how long a relay can hold a command back and release it:
// the frames themselves carry a sequence number and no time.

// e2eLifted are the commands the encrypted control socket runs that
// relayRefusedCommands refuses a relay window.
var e2eLifted = map[string]bool{
	"startAgent": true, "commit": true, "gitPush": true, "gitPull": true,
	"ghPRComment": true, "ghIssueComment": true,
	"sendPrompt": true, "recordPane": true, "remoteRevoke": true, "remoteRename": true,
}

const (
	actChallengeLife = 15 * time.Second
	// actChallengesMax is how many unused ones a socket holds.
	actChallengesMax = 8
)

const (
	e2eNotAllowed = "Not done. This window needs its key verified and Control agents turned on for this device, set on the machine Flockdeck runs on, and the relay has to be reachable to check them"
	e2eStale      = "Not done. The request was not fresh, so it may have been held back on the way. Try again"
	e2eOnly       = "That is for the encrypted control connection only"
)

type actChallengeMsg struct {
	Type      string `json:"type"`
	Req       string `json:"req,omitempty"`
	Challenge string `json:"challenge"`
	ExpiresMS int    `json:"expiresMs"`
}

// freshKeyer answers a key from a roster fetched recently, or not at all.
type freshKeyer interface {
	E2EDeviceKeyFresh(ctx context.Context, deviceID string, origin remote.KeyOrigin) ([]byte, bool)
}

func (s *Server) freshDeviceKey(ctx context.Context, device string, origin remote.KeyOrigin) ([]byte, bool) {
	k, ok := s.remoteAccess().(freshKeyer)
	if !ok {
		return nil, false
	}
	return k.E2EDeviceKeyFresh(ctx, device, origin)
}

// mayAct is the rights as they stand now, with the usual key the latest fresh
// lookup gave. It asks nothing of the relay, so the workspace goroutine may call
// it.
func (e *controlE2E) mayAct() bool {
	if e == nil || e.in == nil || e.access == nil || !e.in.mayType(e.access()) {
		return false
	}
	e.mu.Lock()
	usual := e.usual
	e.mu.Unlock()
	s, device := e.in.s, e.in.device
	v := s.deviceVerifier()
	return len(usual) > 0 && v != nil &&
		v.DeviceVerifyState(device, remote.KeyOriginUsual, usual) == remote.Verified &&
		s.mayControlWithKey(device, usual)
}

// recheck asks the roster for both keys and then reports mayAct. Any lookup that
// cannot answer is a no, and a desk key other than the socket's ends the socket.
func (e *controlE2E) recheck(ctx context.Context) bool {
	if e == nil || e.in == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, ptyLookBound)
	defer cancel()
	s, device := e.in.s, e.in.device
	desk, ok := s.freshDeviceKey(ctx, device, remote.KeyOriginDesk)
	if !ok || len(desk) == 0 {
		return false
	}
	e.in.mu.Lock()
	same := bytes.Equal(desk, e.in.key)
	e.in.mu.Unlock()
	if !same {
		e.refuse(ptyKeyChanged)
		return false
	}
	usual, ok := s.freshDeviceKey(ctx, device, remote.KeyOriginUsual)
	if !ok {
		return false
	}
	e.mu.Lock()
	e.usual = usual
	e.mu.Unlock()
	return e.mayAct()
}

func (e *controlE2E) newChallenge() (string, bool) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", false
	}
	n := hex.EncodeToString(b[:])
	now := time.Now()
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.challenges == nil {
		e.challenges = map[string]time.Time{}
	}
	for k, until := range e.challenges {
		if !now.Before(until) {
			delete(e.challenges, k)
		}
	}
	if len(e.challenges) >= actChallengesMax {
		return "", false
	}
	e.challenges[n] = now.Add(actChallengeLife)
	return n, true
}

// takeChallenge uses one up. A challenge counts once, on the socket it was
// given to, until it expires.
func (e *controlE2E) takeChallenge(n string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	until, ok := e.challenges[n]
	delete(e.challenges, n)
	return ok && time.Now().Before(until)
}

// sendActChallenge answers actChallenge.
func (s *Server) sendActChallenge(c *controlClient, cmd command) {
	if c.enc == nil {
		c.notifyReq(e2eOnly, true, cmd.Req)
		return
	}
	n, ok := c.enc.newChallenge()
	if !ok {
		c.notifyReq("Too many requests are waiting. Try again in a moment", true, cmd.Req)
		return
	}
	c.sendJSON(actChallengeMsg{Type: "actChallenge", Req: clampReq(cmd.Req), Challenge: n, ExpiresMS: int(actChallengeLife / time.Millisecond)})
}

// admitE2E holds a lifted command from the encrypted control socket to the
// challenge and to fresh rights, and writes it to the device log: the command
// and the device, no text. It reports whether the command goes on. Every other
// connection and command goes on to its own rules.
func (s *Server) admitE2E(c *controlClient, cmd command) bool {
	// Renaming this machine is not lifted, and goes on to be refused.
	if c.enc == nil || !e2eLifted[cmd.Cmd] || (cmd.Cmd == "remoteRename" && cmd.Kind == remote.KindHost) {
		return true
	}
	why, reason := "", ""
	switch {
	case !c.enc.takeChallenge(cmd.Challenge):
		why, reason = e2eStale, "stale"
	case !c.enc.recheck(context.Background()):
		why, reason = e2eNotAllowed, "not-allowed"
	}
	if why == "" {
		s.auditE2EAct(c, cmd, "")
		return true
	}
	if record, _, _ := s.approvals.denial("control-e2e:"+c.device, false); record {
		s.auditE2EAct(c, cmd, reason)
	}
	c.notifyReq(why, true, cmd.Req)
	return false
}

func (s *Server) auditE2E(c *controlClient, cmd, reason string) {
	s.approvals.auditAsync(auditEvent{Event: "control-e2e", Device: c.device, Kind: cmd, Reason: reason})
}

// auditE2EAct is auditE2E for a lifted command. An unpairing or a renaming also
// names the device it is aimed at and the new name. The line is written before
// the relay is asked, so one that was admitted reads "attempt", not success.
func (s *Server) auditE2EAct(c *controlClient, cmd command, reason string) {
	e := auditEvent{Event: "control-e2e", Device: c.device, Kind: cmd.Cmd, Reason: reason}
	if cmd.Cmd == "remoteRevoke" || cmd.Cmd == "remoteRename" {
		e.Target = clampReq(cmd.ID)
		if name, err := remote.CheckName(cmd.Name); err == nil && cmd.Cmd == "remoteRename" {
			e.Name = name
		}
		if e.Reason == "" {
			e.Reason = "attempt"
		}
	}
	s.approvals.auditAsync(e)
}

// lifted reports whether the encrypted control socket's rights hold now. It is
// false for every other connection.
func (c *controlClient) lifted() bool { return c.enc != nil && c.enc.mayAct() }

// mayStillIn is the look taken before a write to a folder: nothing more is asked
// of a folder in the known projects, which any relay window may act in.
func (s *Server) mayStillIn(c *controlClient, dir string) bool {
	return c.enc == nil || s.remotePathKnown(dir) || c.mayStillAct()
}

// mayStillWorktree is mayStillIn for adding or removing a worktree.
func (s *Server) mayStillWorktree(c *controlClient, cmd, repo, branch, path string) bool {
	return c.enc == nil || s.remoteWorktreeOK(cmd, repo, branch, path) || c.mayStillAct()
}

// mayStillAct is the look taken where an admitted command acts, off the
// workspace goroutine. A connection that is not the encrypted control socket was
// held to its own rules before, and is not asked.
func (c *controlClient) mayStillAct() bool {
	return c.enc == nil || c.enc.recheck(context.Background())
}
