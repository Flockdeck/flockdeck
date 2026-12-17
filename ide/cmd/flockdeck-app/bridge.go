package main

import (
	"encoding/json"
	"net/url"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/attention"
)

// The messages the page posts to the app, beside chooseFolder. Those that
// end in ":" carry JSON after the name. web/src/app/desktopPost.ts has the other
// side.
const (
	readyMessage      = "flockdeck:ready"
	notifyMessage     = "flockdeck:notify:"
	notifyTestMessage = "flockdeck:notifyTest"
	menuMessage       = "flockdeck:menu:"
	openMessage       = "flockdeck:open:"
	unsavedMessage    = "flockdeck:unsaved:"
)

// pageMessage is one message from the page, read.
type pageMessage struct {
	kind  string // one of the message names, without its body
	prefs attention.Prefs
	menu  []menuAction
	url   string // a web address to open in the browser
	on    bool   // whether the page has unsaved edits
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
	case strings.HasPrefix(message, openMessage):
		var u string
		if json.Unmarshal([]byte(message[len(openMessage):]), &u) != nil {
			return pageMessage{}, false
		}
		u, ok := webAddress(u)
		if !ok {
			return pageMessage{}, false
		}
		return pageMessage{kind: openMessage, url: u}, true
	case strings.HasPrefix(message, unsavedMessage):
		var on bool
		if json.Unmarshal([]byte(message[len(unsavedMessage):]), &on) != nil {
			return pageMessage{}, false
		}
		return pageMessage{kind: unsavedMessage, on: on}, true
	}
	return pageMessage{}, false
}

// command is what the tray, a notification or the macOS menu asks of the
// page: open a session, Pair a device, Updates, Quit's question, or a shortcut.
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

// webAddress is raw as the browser is given it, if it is a web address. The
// system opens whatever it is handed, a file or a program included, so
// nothing else goes.
func webAddress(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" && u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", false
	}
	clean, err := application.ValidateAndSanitizeURL(u.String())
	return clean, err == nil
}
