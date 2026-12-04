package main

import (
	"context"
	"testing"

	"github.com/jmwri/flockdeck/internal/server"
)

func TestARemoteInstallIsNeverOlder(t *testing.T) {
	for target, want := range map[string]bool{
		"v1.5.0": true, "v1.5.1": true, "v2.0.0": true, "v1.6.0-rc.1": true,
		"v1.4.9": false, "v0.1.0": false, "v1.5.0-rc.1": false, "v1.5.0-0": false,
		"": false, "latest": false, "v2": false, "v1.6": false, "dev": false,
		"v9.0.0/../v0.1.0": false, "v9.0.0-/../../v0.1.0": false, "v9.0.0?x": false,
		"v1.4.0+v9.0.0": false, "v99999999999999999999.0.0": false,
		"v1.6.0-1-gabc1234": false, " v2.0.0": false, "V2.0.0": false,
	} {
		if got := notOlder(target, "v1.5.0"); got != want {
			t.Errorf("notOlder(%q) = %v, want %v", target, got, want)
		}
	}
}

// An older or malformed tag is refused before anything is looked up.
func TestInstallVersionNowRefusesAnOlderTagForARemoteWindow(t *testing.T) {
	was := version
	version = "v1.5.0"
	defer func() { version = was }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, target := range []string{"v1.4.0", "v1.5.0-rc.1", "latest", "v9.0.0/../v1.0.0"} {
		msg, isErr := installVersionNow(ctx, nil, target, server.InstallGuard{NoOlder: true})
		if !isErr || msg != noOlderRemote {
			t.Errorf("%s: %q", target, msg)
		}
	}
}
