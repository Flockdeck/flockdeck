package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/account"
	"github.com/jmwri/flockdeck/ide/internal/state"
)

func TestLaunchArgs(t *testing.T) {
	for _, c := range []struct {
		args   []string
		launch bool
		bad    bool
	}{
		{nil, true, false},
		{[]string{"-C", "proj"}, true, false},
		{[]string{"-C=proj"}, true, false},
		{[]string{"--C", "proj"}, true, false},
		{[]string{"-C"}, true, true},
		{[]string{"-C="}, true, true},
		{[]string{"-C", "proj", "serve"}, false, false},
		{[]string{"serve"}, false, false},
		{[]string{"nope"}, false, false},
		{[]string{"-x"}, false, false},
		{[]string{"--help"}, false, false},
	} {
		launch, bad := launchArgs(c.args)
		if launch != c.launch || (bad != nil) != c.bad {
			t.Errorf("%v: got %v %v", c.args, launch, bad)
		}
	}
}

func TestRunNeverPrintsUsageForNoArguments(t *testing.T) {
	var errOut strings.Builder
	if code := run(context.Background(), []string{"-C"}, nil, io.Discard, &errOut); code != 2 || !strings.Contains(errOut.String(), "-C needs a directory") {
		t.Errorf("exit %d, %q", code, errOut.String())
	}
}

// fake is a launcher with a state directory of its own and a program in a
// directory of its own.
type fake struct {
	l           launcher
	dir, bin    string
	apps, hosts int
	browsed     []string
}

func newFake(t *testing.T) *fake {
	f := &fake{dir: t.TempDir(), bin: t.TempDir()}
	f.l = launcher{
		dir:      func() (string, error) { return f.dir, nil },
		exe:      func() (string, error) { return filepath.Join(f.bin, "flockdeck"), nil },
		lookPath: func(string) (string, error) { return "", errors.New("not on PATH") },
		startApp: func(string) error { f.apps++; return nil },
		browse:   func(u string) error { f.browsed = append(f.browsed, u); return nil },
		wait:     3 * time.Second,
	}
	return f
}

func (f *fake) addApp(t *testing.T) string {
	p := filepath.Join(f.bin, appName())
	if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLaunchOpensTheWindowBesideTheProgram(t *testing.T) {
	f := newFake(t)
	f.addApp(t)
	f.l.startHost = func(string) error { t.Error("the window starts the host, not the launcher"); return nil }
	if code := f.l.launch(context.Background(), io.Discard); code != 0 || f.apps != 1 || len(f.browsed) != 0 {
		t.Errorf("exit %d, %d windows, %v", code, f.apps, f.browsed)
	}
}

func TestLaunchFindsTheWindowOnPath(t *testing.T) {
	f := newFake(t)
	f.l.lookPath = func(string) (string, error) { return "/opt/bin/flockdeck-app", nil }
	var got string
	f.l.startApp = func(p string) error { got = p; return nil }
	if code := f.l.launch(context.Background(), io.Discard); code != 0 || got != "/opt/bin/flockdeck-app" {
		t.Errorf("exit %d, started %q", code, got)
	}
}

func TestLaunchWithoutAWindowStartsOneHostAndOpensTheBrowser(t *testing.T) {
	f := newFake(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")
	f.l.startHost = func(string) error {
		return state.WriteHost(f.dir, state.HostInfo{Addr: addr, Token: "tok"})
	}
	starts := 0
	start := f.l.startHost
	f.l.startHost = func(s string) error { starts++; return start(s) }
	for range 2 {
		if code := f.l.launch(context.Background(), io.Discard); code != 0 {
			t.Fatal("exit", code)
		}
	}
	// The second run attached to the host the first one started.
	if starts != 1 {
		t.Errorf("host started %d times", starts)
	}
	want := srv.URL + "/#token=tok"
	if len(f.browsed) != 2 || f.browsed[0] != want || f.browsed[1] != want {
		t.Errorf("opened %v, want %s twice", f.browsed, want)
	}
}

func TestLaunchSaysWhenNoHostStartsOrTheBrowserFails(t *testing.T) {
	f := newFake(t)
	f.l.startHost = func(string) error { return nil }
	f.l.wait = 200 * time.Millisecond
	var errOut strings.Builder
	if code := f.l.launch(context.Background(), &errOut); code != 1 || !strings.Contains(errOut.String(), "did not start") {
		t.Errorf("exit %d, %q", code, errOut.String())
	}

	f = newFake(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	state.WriteHost(f.dir, state.HostInfo{Addr: strings.TrimPrefix(srv.URL, "http://"), Token: "secret-token"})
	f.l.browse = func(string) error { return errors.New("no browser") }
	errOut.Reset()
	if code := f.l.launch(context.Background(), &errOut); code != 1 || strings.Contains(errOut.String(), "secret-token") || !strings.Contains(errOut.String(), srv.URL) {
		t.Errorf("exit %d, %q", code, errOut.String())
	}
}

func TestNoOpenEnvOpensNothing(t *testing.T) {
	t.Setenv(noOpenEnv, "1")
	dir := t.TempDir()
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	l := realLauncher()
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	state := t.TempDir()
	l.dir = func() (string, error) { return state, nil }
	// A host that answers, so that none is started either.
	if err := writeHost(state, strings.TrimPrefix(srv.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	// Were a window or browser opened, the test would be on screen.
	if code := l.launch(context.Background(), io.Discard); code != 0 {
		t.Fatal("exit", code)
	}
	if !l.noApp {
		t.Error("the window was looked for")
	}
	// Nor does a running host open a page when it is asked to.
	browse := func(string) error { t.Error("a browser was opened"); return nil }
	if err := openPage(browse)("https://billing.example/"); !errors.Is(err, account.ErrOpeningOff) {
		t.Error(err)
	}
}

func writeHost(dir, addr string) error {
	return state.WriteHost(dir, state.HostInfo{Addr: addr, Token: "tok"})
}

// The window is fetched for only when the browser stood in for it.
func TestLaunchFetchesAMissingWindow(t *testing.T) {
	page := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	t.Cleanup(page.Close)
	for _, c := range []struct {
		name        string
		app, noOpen bool
		want        int
	}{
		{name: "no window", want: 1},
		{name: "a window", app: true},
		{name: "nothing to be opened", noOpen: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFake(t)
			if c.app {
				f.addApp(t)
			}
			if err := state.WriteHost(f.dir, state.HostInfo{Addr: page.Listener.Addr().String(), Token: "t"}); err != nil {
				t.Fatal(err)
			}
			fetched := 0
			f.l.noApp = c.noOpen
			f.l.startHost = func(string) error { return nil }
			f.l.fetchApp = func(dir, self string) {
				fetched++
				if dir != f.dir || filepath.Dir(self) != f.bin {
					t.Errorf("fetching with %q and %q", dir, self)
				}
			}
			if code := f.l.launch(context.Background(), io.Discard); code != 0 || fetched != c.want {
				t.Errorf("exit %d, fetched %d times", code, fetched)
			}
		})
	}
}

// With no display (a shell over SSH, a server) the window would fail where
// nobody sees it, and the command said nothing. It now starts nothing and
// says what to run instead.
func TestLaunchWithNoDisplayOpensNothingAndSaysWhy(t *testing.T) {
	f := newFake(t)
	f.addApp(t)
	f.l.display = func() bool { return false }
	f.l.startHost = func(string) error { t.Error("a host was started"); return nil }
	var errOut strings.Builder
	code := f.l.launch(context.Background(), &errOut)
	if code != 1 || f.apps != 0 || len(f.browsed) != 0 || !strings.Contains(errOut.String(), "flockdeck serve") {
		t.Errorf("exit %d, %d windows, %v, %q", code, f.apps, f.browsed, errOut.String())
	}
}

func TestHasDisplay(t *testing.T) {
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		if !hasDisplay() {
			t.Error("Windows and macOS always have a display")
		}
		return
	}
	if hasDisplay() {
		t.Error("no DISPLAY and no WAYLAND_DISPLAY is no display")
	}
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	if !hasDisplay() {
		t.Error("WAYLAND_DISPLAY is a display")
	}
}

// xdg-open can stay for as long as the browser it started. The launcher
// waited for it, so flockdeck did not return to the shell until the browser
// was closed.
func TestLaunchDoesNotWaitForTheBrowserToClose(t *testing.T) {
	f := newFake(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	if err := writeHost(f.dir, strings.TrimPrefix(srv.URL, "http://")); err != nil {
		t.Fatal(err)
	}
	closed := make(chan struct{})
	defer close(closed)
	f.l.browse = func(string) error { <-closed; return nil }
	f.l.browseWait = 50 * time.Millisecond
	code := make(chan int, 1)
	go func() { code <- f.l.launch(context.Background(), io.Discard) }()
	select {
	case c := <-code:
		if c != 0 {
			t.Errorf("exit %d", c)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the launcher waited for the browser to close")
	}
}

// FLOCKDECK_NO_OPEN asks for the host and nothing on screen. With no display
// (a container, a server over SSH) the launcher refused and started nothing.
func TestNoOpenStartsTheHostWithNoDisplay(t *testing.T) {
	f := newFake(t)
	f.l.noApp = true
	f.l.display = func() bool { return false }
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	starts := 0
	f.l.startHost = func(string) error { starts++; return writeHost(f.dir, strings.TrimPrefix(srv.URL, "http://")) }
	var errOut strings.Builder
	if code := f.l.launch(context.Background(), &errOut); code != 0 || starts != 1 {
		t.Errorf("exit %d, %d hosts started, %q", code, starts, errOut.String())
	}
}
