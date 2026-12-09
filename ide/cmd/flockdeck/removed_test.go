package main

import (
	"context"
	"io"
	"strconv"
	"strings"
	"testing"
)

func TestTheOldAppsCommandsSayTheyAreNotHere(t *testing.T) {
	for _, verb := range []string{
		"spawn", "baton", "peer-name", "pane-name", "close", "team", "msg", "inbox", "task",
		"recordings", "agents", "keys", "knowledge", "wake", "helpers", "mcp-server", "acp-adapter",
	} {
		var out, errOut strings.Builder
		code := run(context.Background(), []string{verb, "send", "-x"}, strings.NewReader(""), &out, &errOut)
		said := errOut.String()
		if code != 2 || out.Len() != 0 || strings.Contains(said, "unknown command") ||
			!strings.Contains(said, strconv.Quote(verb)+" is not in this version of Flockdeck yet") ||
			!strings.Contains(said, "https://docs.flockdeck.ai/ide/") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", verb, code, out.String(), said)
		}
	}
	if len(removed) != 17 {
		t.Errorf("%d removed commands: list a new one here too", len(removed))
	}
	var errOut strings.Builder
	if code := run(context.Background(), []string{"frobnicate"}, nil, io.Discard, &errOut); code != 2 || !strings.Contains(errOut.String(), "unknown command") {
		t.Errorf("an unknown word: exit %d, %q", code, errOut.String())
	}
}

func TestVersionAndUpdateExist(t *testing.T) {
	var out, errOut strings.Builder
	if code := run(context.Background(), []string{"version"}, nil, &out, &errOut); code != 0 || out.String() != version+"\n" {
		t.Errorf("version: exit %d, %q %q", code, out.String(), errOut.String())
	}
	// A test build is not from a release, so this reaches no network.
	out.Reset()
	if code := run(context.Background(), []string{"update"}, nil, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "not from a release") {
		t.Errorf("update: exit %d, %q %q", code, out.String(), errOut.String())
	}
	errOut.Reset()
	if code := run(context.Background(), []string{"update", "now"}, nil, &out, &errOut); code != 2 {
		t.Errorf("update with a stray word: exit %d, %q", code, errOut.String())
	}
}
