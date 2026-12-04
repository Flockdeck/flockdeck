package server

// Commands that close or start agents, run programs, change settings or write to
// GitHub. /ws/control passes through the relay in clear, so the relay can write
// any of them itself. A relay window gets them only on /ws/control-e2e, with the
// rights and challenge of control_e2e_act.go. This machine's windows are not
// held back.

// encryptedOnly are those commands, with why. init adds each to
// relayRefusedCommands (so the catalog and the window know) and to e2eLifted.
var encryptedOnly = map[string]string{
	"autoReview":         "switches a permission prompt off",
	"autoReviewDefault":  "switches permission prompts off for new panes",
	"ghInstall":          "runs a package manager",
	"ghLogin":            "signs this machine in to GitHub and sends the one-time code",
	"ghLogout":           "signs this machine out of GitHub",
	"ghPRCreate":         "writes to GitHub",
	"ghIssueCreate":      "writes to GitHub",
	"gitFetch":           "runs git against a remote",
	"newTab":             "starts a program",
	"splitPane":          "starts a program",
	"openProject":        "opens a folder and starts an agent in it",
	"resumeConversation": "starts an agent",
	"closePane":          "ends a program",
	"closeTab":           "ends programs",
	"closeFinishedPanes": "ends programs",
	"closeProject":       "ends programs",
	"removeProject":      "ends programs",
	"restartPane":        "ends and starts a program",
	"worktreeRemove":     "deletes a folder, with unsaved work when forced",
	"worktreePrune":      "deletes git's record of worktrees",
	"setAgentDefault":    "changes what new panes run",
	"setRouting":         "changes which agent gets a task",
	"clearRoutingLog":    "deletes a record",
	"pushNotify":         "changes what every paired device is sent",
	"pushAnonymous":      "changes what every paired device is sent",
	"pushDelay":          "changes what every paired device is sent",
}

const needsEncrypted = "Not done. That needs the encrypted connection, with this window's key verified on the machine Flockdeck runs on"

func init() {
	for name, why := range encryptedOnly {
		relayRefusedCommands[name] = "only the encrypted control connection carries it: it " + why
		e2eLifted[name] = true
	}
}

// refusePlainRelay answers a command of encryptedOnly from a relay window that
// is neither of the encrypted connections, and reports whether it did. A sealed
// connection is held to its own table, which names none of these.
func (c *controlClient) refusePlainRelay(cmd command) bool {
	if !c.remote || c.enc != nil || c.liftsRelayRefusal(cmd.Cmd) || encryptedOnly[cmd.Cmd] == "" {
		return false
	}
	c.notifyReq(needsEncrypted, true, cmd.Req)
	return true
}
