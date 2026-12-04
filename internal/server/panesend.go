package server

import (
	"time"

	"github.com/jmwri/flockdeck/internal/structured"
)

// paneSendMsg is the answer to a paneSend that was accepted. Queued says the
// pane was in the middle of a turn, so the text waits behind it; Shell says
// the pane is a plain shell.
type paneSendMsg struct {
	Type   string `json:"type"`
	ID     string `json:"id"`
	Queued bool   `json:"queued"`
	Shell  bool   `json:"shell"`
	// Waiting says the pane was waiting on a question put to the user.
	Waiting bool `json:"waiting,omitempty"`
	Routed  bool `json:"routed,omitempty"`
	// Req is the req of the command, when it had one.
	Req string `json:"req,omitempty"`
}

// paneSend types cmd.Text into the pane named by cmd.ID and submits it, for
// any pane open in the workspace. The pane need not be in the tab on screen,
// and the text goes to that pane alone whatever the broadcast is set to.
// cmd.AllowShell is the caller's say-so for a shell: without it a shell pane is refused.
// A refusal comes back as an error notice, an accepted send as a paneSend
// message. Both carry cmd.Req when the window sent one, so it can tell which
// send each answers; the notice that says the Enter did not take does too.
//
// A window reached through the relay is refused for now. Decision: whether and
// how a remote device may send text into a pane is not decided (the phone
// scope), so the desk is the only place it is sent from; this refusal is the
// place to lift when it is.
// Plan v8 locks this: structured (ACP) panes stay desktop-only until a sealed
// team socket exists; a terminal pane can be approved from a phone only through
// the drawer's choice buttons on the sealed terminal path; merges are desk-only.
func (s *Server) paneSend(c *controlClient, cmd command) {
	if c.limited() && !c.liftsRelayRefusal("paneSend") {
		c.notifyReq(paneSendDeskOnly, true, cmd.Req)
		return
	}
	if len(cmd.Images) == 0 {
		s.sendToPane(c, cmd, nil)
		return
	}
	// A send with pictures reads files, and handleCommand runs on the window's
	// read loop, so the read is rate limited and done on a goroutine of its own:
	// one window cannot stall its other commands, or the disk, with it.
	if !c.sendImagesLimit.allow(sendImagesRateLimit, sendImagesRateWindow) {
		c.notifyReq("Too many pictures were sent too quickly. Try again in a moment", true, cmd.Req)
		return
	}
	go func() {
		defer s.surviveFor(c, "sending a prompt with pictures")
		root, err := uploadsRoot()
		var images []structured.Image
		if err == nil {
			images, err = loadPaneImages(root, cmd.ID, cmd.Images)
		}
		if err != nil {
			c.notifyReq(err.Error(), true, cmd.Req)
			return
		}
		s.sendToPane(c, cmd, images)
	}()
}

// sendImagesRateLimit and sendImagesRateWindow bound a window's paneSend calls
// that name pictures.
const (
	sendImagesRateLimit  = 6
	sendImagesRateWindow = 10 * time.Second
)

// sendToPane hands the text, and the pictures already read, to the workspace.
func (s *Server) sendToPane(c *controlClient, cmd command, images []structured.Image) {
	s.do(func() {
		if !c.stillAllowed(cmd) {
			return
		}
		res, err := s.ws.SendToPaneImages(cmd.ID, cmd.Text, images, cmd.AllowShell, func(err error) { c.notifyReq(err.Error(), true, cmd.Req) })
		if err != nil {
			c.notifyReq(err.Error(), true, cmd.Req)
			return
		}
		c.sendJSON(paneSendMsg{Type: "paneSend", ID: cmd.ID, Queued: res.Queued, Shell: res.Shell, Waiting: res.Waiting, Routed: res.Routed, Req: cmd.Req})
	})
}

// paneSendDeskOnly is what a window reached through the relay is told.
const paneSendDeskOnly = "Sending text into a pane is done on the machine Flockdeck runs on, not from a window reached through the relay"
