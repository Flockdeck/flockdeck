package api

import (
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/id"
)

// A helper command sends the launch's token only to the host's endpoint on
// this computer, for a session id that is one.
func TestHelperCommandsSendOnlyToTheLocalHost(t *testing.T) {
	session := id.New(8)
	t.Setenv(EnvHelperToken, "secret")
	t.Setenv(EnvLaunch, "launch")
	host, ok := ToHost("http://127.0.0.1:4100/hook", session)
	if !ok || host.url != "http://127.0.0.1:4100/hook?session="+session || host.token != "secret" || host.launch != "launch" || !host.HasToken() {
		t.Fatalf("%+v %v", host, ok)
	}
	for _, refused := range []struct{ endpoint, id string }{
		{"http://example.com:4100/hook", session},
		{"http://localhost:4100/hook", session},
		{"https://127.0.0.1:4100/hook", session},
		{"http://127.0.0.1:4100/hook", "../x"},
	} {
		if _, ok := ToHost(refused.endpoint, refused.id); ok {
			t.Errorf("sent to %s for %q", refused.endpoint, refused.id)
		}
	}
	t.Setenv(EnvHelperToken, "")
	if host, _ := ToHost("http://127.0.0.1:4100/hook", session); host.HasToken() {
		t.Error("a token with none in the environment")
	}
}
