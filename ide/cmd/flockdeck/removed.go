package main

import (
	"fmt"
	"io"
)

// removed are the commands of the v0.9 app that this program does not have.
// Scripts and agent instructions written for that app still run them, and
// "unknown command" would read as a broken install.
var removed = map[string]bool{
	"acp-adapter": true, "agents": true, "baton": true, "close": true,
	"helpers": true, "inbox": true, "keys": true, "knowledge": true,
	"mcp-server": true, "msg": true, "pane-name": true, "peer-name": true,
	"recordings": true, "spawn": true, "task": true, "team": true, "wake": true,
}

// releaseNotes says what version 1.0 left behind, and why.
const releaseNotes = "https://github.com/Flockdeck/flockdeck/releases/tag/v1.0.0"

func notHere(verb string, stderr io.Writer) int {
	fmt.Fprintf(stderr, "flockdeck: %q is not in this version of Flockdeck yet.\n"+
		"Why: %s\nDocs: https://docs.flockdeck.ai/ide/\n", verb, releaseNotes)
	return 2
}
