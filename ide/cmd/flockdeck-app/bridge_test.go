package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/jmwri/flockdeck/ide/cmd/flockdeck-app/attention"
)

// The page's messages are read with their bodies; one that does not parse,
// or that the app does not know, is ignored.
func TestThePagesMessagesAreRead(t *testing.T) {
	for message, want := range map[string]pageMessage{
		"flockdeck:chooseFolder": {kind: chooseFolder},
		"flockdeck:ready":        {kind: readyMessage},
		"flockdeck:notifyTest":   {kind: notifyTestMessage},
		`flockdeck:notify:{"notify":false,"finished":true,"helpers":false}`: {kind: notifyMessage, prefs: attention.Prefs{Finished: true}},
		// A setting the page does not send keeps its default.
		`flockdeck:notify:{"notify":true,"finished":false}`:                             {kind: notifyMessage, prefs: attention.Prefs{Notify: true, Helpers: true}},
		`flockdeck:notify:{"notify":true,"finished":false,"helpers":true,"names":true}`: {kind: notifyMessage, prefs: attention.Prefs{Notify: true, Helpers: true, Names: true}},
	} {
		got, ok := readMessage(message)
		if !ok || got.kind != want.kind || got.prefs != want.prefs {
			t.Errorf("%s: %+v %v", message, got, ok)
		}
	}
	m, ok := readMessage(`flockdeck:menu:[{"id":"settings","label":"Settings","menu":"app","accel":"CmdOrCtrl+,"}]`)
	if !ok || len(m.menu) != 1 || m.menu[0] != (menuAction{ID: "settings", Label: "Settings", Menu: "app", Accel: "CmdOrCtrl+,"}) {
		t.Errorf("menu: %+v %v", m, ok)
	}
	for message, on := range map[string]bool{"flockdeck:unsaved:true": true, "flockdeck:unsaved:false": false} {
		if m, ok := readMessage(message); !ok || m.kind != unsavedMessage || m.on != on {
			t.Errorf("%s: %+v %v", message, m, ok)
		}
	}
	for _, bad := range []string{"flockdeck:notify:{", "flockdeck:menu:nope", "flockdeck:unsaved:yes", "flockdeck:somethingElse", ""} {
		if _, ok := readMessage(bad); ok {
			t.Errorf("%q was read", bad)
		}
	}
}

// A command reaches the page as an event whose detail is safe script.
func TestACommandIsSafeScript(t *testing.T) {
	got := commandScript(command{Kind: "session", ID: "</script> "})
	want := `window.dispatchEvent(new CustomEvent("flockdeck:command",{detail:{"kind":"session","id":"\u003c/script\u003e\u2028"}}))`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// The notification settings outlive the window, and the defaults stand in
// for settings never sent or that cannot be read.
func TestTheNotificationSettingsAreKept(t *testing.T) {
	dir := t.TempDir()
	f := newPrefsFile(dir)
	if f.load() != attention.DefaultPrefs {
		t.Error("no file is not the defaults")
	}
	p := attention.Prefs{Notify: false, Finished: true}
	if err := f.save(p); err != nil {
		t.Fatal(err)
	}
	if got := newPrefsFile(dir).load(); got != p {
		t.Errorf("kept %+v, want %+v", got, p)
	}
	if err := os.WriteFile(filepath.Join(dir, "app-notifications.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if f.load() != attention.DefaultPrefs {
		t.Error("a file that cannot be read is not the defaults")
	}
}

// A click on a notification is about the session it carried; a failed
// response is about nothing.
func TestAClickIsAboutTheNoticesSession(t *testing.T) {
	n, ok := clicked(notifications.NotificationResult{Response: notifications.NotificationResponse{UserInfo: map[string]any{"session": "s1"}}})
	if !ok || n.SessionID != "s1" {
		t.Errorf("%+v %v", n, ok)
	}
	n, ok = clicked(notifications.NotificationResult{Response: notifications.NotificationResponse{UserInfo: map[string]any{"session": "", "updates": true}}})
	if !ok || !n.Updates || n.SessionID != "" {
		t.Errorf("a release's notice: %+v %v", n, ok)
	}
	if _, ok := clicked(notifications.NotificationResult{Error: errors.New("denied")}); ok {
		t.Error("a failed response was a click")
	}
}

// A link reaches the browser only as a web address: the system opens whatever
// it is given, a file or a program included.
func TestOnlyWebAddressesAreOpened(t *testing.T) {
	m, ok := readMessage(`flockdeck:open:"https://flockdeck.ai/docs?a=1#b"`)
	if !ok || m.kind != openMessage || m.url != "https://flockdeck.ai/docs?a=1#b" {
		t.Errorf("https: %+v %v", m, ok)
	}
	// What a command line would read differently is escaped.
	if m, ok := readMessage(`flockdeck:open:"https://a.example/x y\"&calc"`); !ok || m.url != "https://a.example/x%20y%22&calc" {
		t.Errorf("escaped: %+v %v", m, ok)
	}
	for _, bad := range []string{
		`flockdeck:open:"file:///C:/Windows/System32/calc.exe"`,
		`flockdeck:open:"C:\\Windows\\System32\\calc.exe"`,
		`flockdeck:open:"javascript:alert(1)"`,
		`flockdeck:open:"ms-settings:privacy"`,
		`flockdeck:open:"https:///nohost"`,
		`flockdeck:open:"https://user:pass@flockdeck.ai/"`,
		`flockdeck:open:https://a.example/`,
	} {
		if m, ok := readMessage(bad); ok {
			t.Errorf("%s was read as %q", bad, m.url)
		}
	}
}
