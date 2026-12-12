package main

import (
	"errors"
	"testing"
)

// Only the host's own page may post to the app: not another page on this
// computer, such as a development server a link in the window opened.
func TestOnlyTheHostsOwnPageIsHeard(t *testing.T) {
	const page = "http://127.0.0.1:52811/?window=app#token=secret"
	for origin, want := range map[string]bool{
		"http://127.0.0.1:52811":             true,
		"http://127.0.0.1:52811/?window=app": true,
		"http://127.0.0.1:3000":              false,
		"http://localhost:52811":             false,
		"http://[::1]:52811/":                false,
		"https://127.0.0.1:52811/":           false,
		"https://app.flockdeck.ai/":          false,
		"file:///C:/x.html":                  false,
		"null":                               false,
		"":                                   false,
	} {
		if fromPage(origin, page) != want {
			t.Errorf("%q: %v", origin, !want)
		}
	}
	if fromPage("http://127.0.0.1:52811", "") {
		t.Error("heard a page while the window shows no host's page")
	}
}

// The reply is a script that hands the page the folder, or why there is none.
func TestTheFolderReplyIsSafeScript(t *testing.T) {
	const head = `window.dispatchEvent(new CustomEvent("flockdeck:folder",{detail:`
	for _, c := range []struct {
		path string
		err  error
		want string
	}{
		{`C:\Users\jim\code`, nil, `{"path":"C:\\Users\\jim\\code"}`},
		{"", nil, `{}`},
		{"/tmp/</script>\u2028", nil, `{"path":"/tmp/\u003c/script\u003e\u2028"}`},
		{"", errors.New("no dialog"), `{"error":"no dialog"}`},
	} {
		if got := folderReply(c.path, c.err); got != head+c.want+"}))" {
			t.Errorf("%q: %s", c.path, got)
		}
	}
}
