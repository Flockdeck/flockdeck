package main

import (
	"errors"
	"testing"
)

// Only the host's own page, on this computer, may open the folder dialog.
func TestOnlyALocalPageAsksForTheFolderDialog(t *testing.T) {
	for origin, want := range map[string]bool{
		"http://127.0.0.1:52811/?window=app": true,
		"http://[::1]:52811/":                true,
		"http://localhost:52811":             true,
		"https://app.flockdeck.ai/":          false,
		"http://192.168.1.4:52811/":          false,
		"file:///C:/x.html":                  false,
		"":                                   false,
	} {
		if local(origin) != want {
			t.Errorf("%q: %v", origin, !want)
		}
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
