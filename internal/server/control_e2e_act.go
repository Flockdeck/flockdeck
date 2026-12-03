package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"time"

	"github.com/jmwri/flockdeck/internal/remote"
)

// A device that is full, and whose desk key is marked verified, is treated on
// /ws/control-e2e as a window on this machine (e2e_desk.go). Everything here is
// keyed on controlClient.enc, which only handleControlE2E sets, and never on
// deskOrigin or page: the plain socket's headers are the relay's to write.
//
// The commands in e2eLifted act on the machine, and also need a challenge this
// socket was given in the last actChallengeLife, not used before, and a roster
// lookup made then: a relay that cannot be asked is a no. The window fetches
// the challenge itself, so the person never sees it. It bounds how long a relay
// can hold a command back and release it: the frames carry a sequence number
// and no time.
//
// Browsing the machine, and a command that names a folder outside the known
// projects (refuseRemotePaths, browse), need the fresh lookup and no challenge.

// e2eLifted are the commands the encrypted control socket asks a challenge for.
// init adds encryptedOnly and deskActs.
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
	e2eNotAllowed = "Not done. This window needs its key verified for this device on the machine Flockdeck runs on, the device has to be a full one, and the relay has to be reachable to check the key"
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

// mayAct is the rights as they stand now: the device is full, and the desk key
// the socket handshook with is marked verified. It asks nothing of the relay,
// so the workspace goroutine may call it.
func (e *controlE2E) mayAct() bool {
	return e != nil && e.in != nil && e.access != nil && e.in.mayType(e.access())
}

// recheck asks the roster for the desk key and then reports mayAct. A lookup
// that cannot answer is a no, and a key other than the socket's ends the socket.
func (e *controlE2E) recheck(ctx context.Context) bool {
	if e == nil || e.in == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, ptyLookBound)
	defer cancel()
	desk, ok := e.in.s.freshDeviceKey(ctx, e.in.device, remote.KeyOriginDesk)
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
	if c.enc == nil || !e2eLifted[cmd.Cmd] {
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
		s.auditE2E(c, cmd.Cmd, "")
		return true
	}
	if record, _, _ := s.approvals.denial("control-e2e:"+c.device, false); record {
		s.auditE2E(c, cmd.Cmd, reason)
	}
	c.notifyReq(why, true, cmd.Req)
	return false
}

func (s *Server) auditE2E(c *controlClient, cmd, reason string) {
	s.approvals.auditAsync(auditEvent{Event: "control-e2e", Device: c.device, Kind: cmd, Reason: reason})
}

// lifted reports whether the encrypted control socket's rights hold now. It is
// false for every other connection.
func (c *controlClient) lifted() bool { return c.enc != nil && c.enc.mayAct() }

// mayStillWorktree is the look taken before adding a worktree: nothing more is
// asked of one in the known projects, which any relay window may add.
func (s *Server) mayStillWorktree(c *controlClient, cmd, repo, branch, path string) bool {
	return c.enc == nil || s.remoteWorktreeOK(cmd, repo, branch, path) || c.mayStillAct()
}

// stillMay is mayStillAct without asking the relay, for the workspace goroutine:
// the rights as they stand now.
func (c *controlClient) stillMay() bool { return c.enc == nil || c.enc.mayAct() }

// stillAllowed is stillMay for a command about to act, telling the window when
// the answer is no.
func (c *controlClient) stillAllowed(cmd command) bool {
	if c.stillMay() {
		return true
	}
	c.notifyReq(e2eNotAllowed, true, cmd.Req)
	return false
}

// mayStillAct is the look taken where an admitted command acts, off the
// workspace goroutine. A connection that is not the encrypted control socket was
// held to its own rules before, and is not asked.
func (c *controlClient) mayStillAct() bool {
	return c.enc == nil || c.enc.recheck(context.Background())
}
