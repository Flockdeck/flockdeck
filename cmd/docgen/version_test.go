package main

import (
	"os"
	"path/filepath"
	"testing"
)

// The release is the tag in the docs repository's stamp, and a docs tree
// with no stamp, or an empty one, is an error rather than pages that name no
// release.
func TestStampedVersion(t *testing.T) {
	out := t.TempDir()
	if _, err := stampedVersion(out); err == nil {
		t.Error("no stamp: no error")
	}
	stamp := filepath.Join(out, stampFile)
	if err := os.WriteFile(stamp, []byte("\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := stampedVersion(out); err == nil {
		t.Error("an empty stamp: no error")
	}
	if err := os.WriteFile(stamp, []byte("v1.0.10 f449e7cc8700ec6188ca69eb8fc1a67efbf1b1ed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := stampedVersion(out); err != nil || got != "v1.0.10" {
		t.Errorf("stampedVersion = %q, %v; want v1.0.10", got, err)
	}
}

// A run is for a Flockdeck release, and refuses anything else as the release
// its pages name.
func TestRunWantsARelease(t *testing.T) {
	self, ide := plainSection(t, selfHostOrder), plainSection(t, ideOrder)
	for _, v := range []string{"v1.0.12", "v1.1.0-rc.1"} {
		if err := run(t.TempDir(), self, ide, defaultURL, defaultRepo, v); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
	for _, v := range []string{"", "1.0.12", "docs-gen-1.0.4", "main"} {
		if err := run(t.TempDir(), self, ide, defaultURL, defaultRepo, v); err == nil {
			t.Errorf("%q: no error", v)
		}
	}
}
