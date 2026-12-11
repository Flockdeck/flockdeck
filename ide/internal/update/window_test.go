package update

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/internal/selfupdate"
)

// windowSetup is a program of the release the fake feed serves, in a directory
// of its own with no window beside it.
func windowSetup(t *testing.T, signedByTrusted bool) (u *Updater, app string) {
	t.Helper()
	was := loads
	loads = func(string) error { return nil }
	t.Cleanup(func() { loads = was })
	t.Setenv(offEnv, "")
	u, exe, _, _ := setup(t, signedByTrusted)
	u.o.Current = feedTag
	return u, filepath.Join(filepath.Dir(exe), window())
}

// onlyTheProgram fails the test if anything but the program, and a window when
// wanted, is left in the install directory.
func onlyTheProgram(t *testing.T, u *Updater, withWindow bool) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(u.o.Exe))
	if err != nil {
		t.Fatal(err)
	}
	want := 1
	if withWindow {
		want = 2
	}
	if len(entries) != want {
		t.Errorf("the install directory holds %v", entries)
	}
	if b, _ := os.ReadFile(u.o.Exe); string(b) != "old program" {
		t.Errorf("the program is now %q", b)
	}
}

func TestFetchWindowPutsTheWindowBesideTheProgram(t *testing.T) {
	u, app := windowSetup(t, true)
	if err := u.FetchWindow(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(app); err != nil || string(b) != "new window" {
		t.Fatalf("window %q, %v", b, err)
	}
	onlyTheProgram(t, u, true)
	// There now, so nothing is asked of the feed again.
	u.o.api = "http://127.0.0.1:1"
	if err := u.FetchWindow(context.Background()); err != nil {
		t.Error(err)
	}
}

func TestFetchWindowInstallsNothingUnverifiedAndWaitsADay(t *testing.T) {
	u, app := windowSetup(t, false)
	if err := u.FetchWindow(context.Background()); err == nil {
		t.Fatal("an archive signed by another key was taken")
	}
	onlyTheProgram(t, u, false)
	if WindowDue(u.o.Dir) {
		t.Error("due again at once")
	}
	u.o.api = "http://127.0.0.1:1"
	if err := u.FetchWindow(context.Background()); err != nil {
		t.Error("tried again within a day:", err)
	}
	old := time.Now().Add(-25 * time.Hour).UTC().Format(time.RFC3339)
	if err := os.WriteFile(filepath.Join(u.o.Dir, lastTryFile), []byte(old+"\nfailed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := u.FetchWindow(context.Background()); err == nil {
		t.Error("not tried again after a day")
	}
	if _, err := os.Stat(app); !os.IsNotExist(err) {
		t.Error("a window appeared", err)
	}
}

// A build with no release key built in cannot tell a signed release from any
// other, so it installs nothing: not an update, and not the window.
func TestABuildWithNoReleaseKeyInstallsNothing(t *testing.T) {
	u, app := windowSetup(t, true)
	t.Cleanup(selfupdate.TrustKeysForTest(nil, nil))
	if err := u.Install(context.Background(), "", false); err == nil || !strings.Contains(err.Error(), "no release key") {
		t.Errorf("Install: %v", err)
	}
	if s := u.State(); s.Staged != "" {
		t.Errorf("staged %q", s.Staged)
	}
	if err := u.FetchWindow(context.Background()); err == nil || !strings.Contains(err.Error(), "no release key") {
		t.Errorf("FetchWindow: %v", err)
	}
	if _, err := os.Stat(app); !os.IsNotExist(err) {
		t.Error("a window appeared", err)
	}
	onlyTheProgram(t, u, false)
}

func TestFetchWindowLeavesThingsAlone(t *testing.T) {
	for name, prepare := range map[string]func(*testing.T, *Updater){
		"turned off":                 func(t *testing.T, u *Updater) { t.Setenv(offEnv, "OFF") },
		"not a release":              func(_ *testing.T, u *Updater) { u.o.Current = "dev" },
		"a release the feed lacks":   func(_ *testing.T, u *Updater) { u.o.Current = "v1.7.0" },
		"a window that cannot start": func(*testing.T, *Updater) { loads = func(string) error { return errors.New("no library") } },
		"no feed":                    func(_ *testing.T, u *Updater) { u.o.api = "http://127.0.0.1:1" },
	} {
		t.Run(name, func(t *testing.T) {
			u, _ := windowSetup(t, true)
			prepare(t, u)
			_ = u.FetchWindow(context.Background())
			onlyTheProgram(t, u, false)
		})
	}
}
