package main

import (
	"encoding/json"
	"strings"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/attention"
)

// The messages the page posts to the app, beside chooseFolder. Those that
// end in ":" carry JSON after the name. web/src/app/desktop.ts has the other
// side.
const (
	readyMessage      = "flockdeck:ready"
	notifyMessage     = "flockdeck:notify:"
	notifyTestMessage = "flockdeck:notifyTest"
	menuMessage       = "flockdeck:menu:"
)

// pageMessage is one message from the page, read.
type pageMessage struct {
	kind  string // one of the message names, without its body
	prefs attention.Prefs
	menu  []menuAction
}

// menuAction is one of the page's actions for the macOS menu: the menu it
// goes in (app, view or go), and its keys in Wails' terms, if it has any.
type menuAction struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Menu  string `json:"menu"`
	Accel string `json:"accel,omitempty"`
}

// readMessage reads a message from the page, or reports that it is not one
// this app knows or its body does not parse.
func readMessage(message string) (pageMessage, bool) {
	switch {
	case message == chooseFolder, message == readyMessage, message == notifyTestMessage:
		return pageMessage{kind: message}, true
	case strings.HasPrefix(message, notifyMessage):
		// A setting the page does not send keeps its default.
		p := attention.DefaultPrefs
		if json.Unmarshal([]byte(message[len(notifyMessage):]), &p) != nil {
			return pageMessage{}, false
		}
		return pageMessage{kind: notifyMessage, prefs: p}, true
	case strings.HasPrefix(message, menuMessage):
		var m []menuAction
		if json.Unmarshal([]byte(message[len(menuMessage):]), &m) != nil {
			return pageMessage{}, false
		}
		return pageMessage{kind: menuMessage, menu: m}, true
	}
	return pageMessage{}, false
}

// command is what the tray, a notification or the macOS menu asks of the
// page: open a session, Pair a device, Quit's question, or a shortcut.
type command struct {
	Kind string `json:"kind"`
	ID   string `json:"id,omitempty"`
}

// commandScript is the script that hands the page a command.
func commandScript(c command) string { return pageEvent("flockdeck:command", c) }

// pageEvent is the script that dispatches the event name on the page's
// window with detail. JSON is a JavaScript expression, and Marshal escapes <,
// > and the line separators.
func pageEvent(name string, detail any) string {
	b, _ := json.Marshal(detail)
	n, _ := json.Marshal(name)
	return `window.dispatchEvent(new CustomEvent(` + string(n) + `,{detail:` + string(b) + `}))`
}
