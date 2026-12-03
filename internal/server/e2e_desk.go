package server

// A full device with a verified desk key, on /ws/control-e2e, is treated as a
// window on this machine: it is sent the same messages, unscrubbed, and may
// send the same commands.
//
// The rule is limited. A check that should let such a window through asks
// c.limited(); a check that asks c.remote holds for it too. Those that still
// ask c.remote are of two kinds. What changes who may reach or control this
// machine stays at it, so that no remote device can give itself or another more
// than it has (keptAtMachine). What happens on the machine's own screen, or is
// about the connection (whether closing the window ends anything), cannot be
// otherwise.

// keptAtMachine are the commands refused to every window reached through the
// relay, with why. Their handlers refuse them; the tests hold them to this
// list.
var keptAtMachine = map[string]string{
	"setDeviceRole":        "roles",
	"setDeviceControl":     "Control agents",
	"setDeviceApprove":     "phone approvals",
	"setApprovalsOff":      "phone approvals",
	"approveChallenge":     "phone approvals and Control agents",
	"remoteVerify":         "key verification",
	"remoteUnverify":       "key verification",
	"remotePair":           "pairing",
	"remoteEnable":         "turning remote access on",
	"remoteDisable":        "turning remote access off",
	"remoteRemove":         "removing remote access",
	"remoteMove":           "moving to another relay",
	"setRemoteArtifacts":   "what paired devices may view",
	"revokeArtifactDevice": "what paired devices may view",
	"stopRemoteArtifacts":  "what paired devices may view",
	"deskConfirmAnswer":    "the yes another device's commit or push waits for",
	"approveBaton":         "the yes another window's or an agent's baton waits for",
}

// deskActs are the commands that act on the machine which the encrypted socket
// gained with this rule. Like the rest of e2eLifted they need a challenge. The
// window's list is DESK_ACTS (ui/src/lib/securecontrol.js).
var deskActs = []string{
	"paneSend", "permissionAnswer", "msgSend", "teamClose", "promote",
	"structuredSet", "structuredShellRun", "structuredShellSend", "structuredQueueSendNow",
	"structuredResume", "structuredSignIn", "structuredRewind", "structuredRewindFiles", "structuredFork",
	"structuredRuleRevoke",
	"approveMerge", "mergeBranch", "runChecks", "confirmChecks", "requestReview", "submitReview",
	"startFromBaton", "restartWithBaton",
	"keySet", "keyClear", "jevKey", "jevStatus", "wakeSwitch", "panes",
	"helperInstall", "helperStart", "helperUninstall",
	"updates", "installVersion", "restart", "quit", "remoteReconnect",
	"structuredQueueEdit", "structuredQueueRemove", "structuredQueueClear", "structuredNewConversation",
	"structuredShellStop", "structuredShellRemove", "structuredCancel", "structuredExport",
	"exportTranscript", "commentAdd", "commentResolve", "commentReopen", "unapproveMerge",
	"checkForUpdate", "helperStop", "helperOpen",
}

func init() {
	for _, name := range deskActs {
		e2eLifted[name] = true
	}
}

// limited reports whether c is held to the refusals and scrubbing of a window
// reached through the relay. It fails closed: only a connection of
// /ws/control-e2e whose rights hold now is let off. The sealed socket of the
// phone has rules of its own (liftsRelayRefusal) and counts as limited.
func (c *controlClient) limited() bool { return c.remote && !c.lifted() }
