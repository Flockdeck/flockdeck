package ollama

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The server gets Flockdeck's settings in place of any the host's
// environment had, and keeps the rest of that environment.
func TestServerGetsFlockdecksSettings(t *testing.T) {
	r := newRig(t, nil)
	t.Setenv("OLLAMA_HOST", "0.0.0.0:1")
	t.Setenv("OLLAMA_CONTEXT_LENGTH", "2048")
	t.Setenv("OLLAMA_MODELS", "shared-models")

	url := r.mustPrepare()

	port := strconv.Itoa(r.spec.Port)
	if url != "http://127.0.0.1:"+port {
		t.Errorf("base URL = %q", url)
	}
	want := map[string]string{
		"OLLAMA_HOST":              "127.0.0.1:" + port,
		"OLLAMA_CONTEXT_LENGTH":    "65536",
		"OLLAMA_FLASH_ATTENTION":   "1",
		"OLLAMA_KV_CACHE_TYPE":     "q8_0",
		"OLLAMA_NUM_PARALLEL":      "1",
		"OLLAMA_MAX_LOADED_MODELS": "1",
		"OLLAMA_KEEP_ALIVE":        "10m0s",
		"OLLAMA_MODELS":            "shared-models",
	}
	if got := r.serverEnv(); !reflect.DeepEqual(got, want) {
		t.Errorf("server env = %v\nwant %v", got, want)
	}
	resp, err := http.Post(url+"/v1/messages", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("/v1/messages at the base URL answered %s", resp.Status)
	}
}

// Sessions on one provider share one server, which stops once the idle
// timeout has passed after the last of them ends.
func TestSessionsShareOneServerUntilIdle(t *testing.T) {
	r := newRig(t, nil)
	r.mustPrepare()
	r.mustPrepare()
	if n := r.starts(); n != 1 {
		t.Fatalf("two sessions started the server %d times", n)
	}
	if st := r.rt.Status(r.spec.ID); st.State != Ready || st.VRAM != 18*gb {
		t.Errorf("status = %+v, want ready with 18 GB of VRAM", st)
	}

	r.rt.Release(r.spec)
	if r.timers.count() != 0 {
		t.Fatal("an idle stop was scheduled while a session was still running")
	}
	r.rt.Release(r.spec)
	r.rt.Release(r.spec) // one too many does nothing
	if n := r.timers.count(); n != 1 {
		t.Fatalf("%d idle stops were scheduled, want 1", n)
	}
	idle := r.timers.last(t)
	if idle.d != defaultIdleTimeout {
		t.Errorf("idle stop after %s, want %s", idle.d, defaultIdleTimeout)
	}
	if !r.answering() {
		t.Fatal("the server stopped before the idle timeout")
	}

	idle.fire()
	if r.answering() {
		t.Error("the server still answers after the idle timeout")
	}
	if st := r.rt.Status(r.spec.ID); st.State != Stopped {
		t.Errorf("status = %+v, want stopped", st)
	}
	want := []State{Starting, Loading, Ready, Stopped}
	if got := r.stateChanges(); !reflect.DeepEqual(got, want) {
		t.Errorf("status changes = %v, want %v", got, want)
	}
}

// Two sessions on one provider asking for different models: Ollama loads one
// at a time, so the second is refused while the first runs, saying which
// model it can have; once the first ends, the second model is loaded.
func TestASecondModelWaitsForTheFirstsSessions(t *testing.T) {
	r := newRig(t, func(c *fakeConfig) { c.Models = []string{model, "other:test"} })
	r.mustPrepare()
	other := r.spec
	other.Model = "other:test"
	_, err := r.rt.Prepare(context.Background(), other)
	if err == nil || !strings.Contains(err.Error(), "running qwen:test for this provider's other sessions") {
		t.Fatalf("Prepare of another model = %v", err)
	}
	if st := r.rt.Status(r.spec.ID); st.State != Ready {
		t.Errorf("the first session's server is %+v", st)
	}
	r.rt.Release(r.spec)
	if _, err := r.rt.Prepare(context.Background(), other); err != nil {
		t.Fatalf("Prepare once the first ended: %v", err)
	}
	if !strings.Contains(r.requests(), "other:test") {
		t.Errorf("other:test was not loaded: %s", r.requests())
	}
}

// A session starting during the idle wait keeps the server, even if the
// pending stop was already on its way.
func TestSessionDuringIdleWaitKeepsServer(t *testing.T) {
	r := newRig(t, nil)
	r.mustPrepare()
	r.rt.Release(r.spec)
	idle := r.timers.last(t)

	r.mustPrepare()
	if !idle.isStopped() {
		t.Error("the pending idle stop was not cancelled")
	}
	idle.fire()
	if !r.answering() || r.rt.Status(r.spec.ID).State != Ready {
		t.Error("a stale idle stop ended a server a session is using")
	}
	if n := r.starts(); n != 1 {
		t.Errorf("the server was started %d times, want 1", n)
	}

	// The second session ends too: only the new wait's stop counts.
	r.rt.Release(r.spec)
	current := r.timers.last(t)
	idle.fire()
	if !r.answering() {
		t.Fatal("the first wait's stop ended the server before the second wait was over")
	}
	current.fire()
	if r.answering() {
		t.Error("the server still answers after the second wait")
	}
}

// A model that does not fit wholly in GPU memory is unloaded and refused:
// part of it in system RAM is what crashed this machine.
func TestModelThatSpillsIntoRAMIsRefused(t *testing.T) {
	r := newRig(t, func(c *fakeConfig) { c.VRAM = 15 * gb })
	_, err := r.prepare()
	if !errors.Is(err, ErrNoGPUFit) || !strings.Contains(err.Error(), "This model doesn't fit in GPU memory at this context length") {
		t.Fatalf("Prepare = %v, want the GPU refusal", err)
	}
	if !strings.Contains(r.requests(), "POST /api/generate model="+model+" keep_alive=0") {
		t.Errorf("the model was not unloaded; requests:\n%s", r.requests())
	}
	r.assertRefused("doesn't fit in GPU memory")
	// And what to do about it.
	r.assertRefused("Lower the context length in Settings > Providers, or choose a smaller model.")
	if st := r.rt.Status(r.spec.ID); st.Code != CodeNoGPUFit {
		t.Errorf("code = %q, want %q", st.Code, CodeNoGPUFit)
	}
}

// Below the free memory floor nothing is loaded.
func TestLowMemoryRefusesBeforeLoading(t *testing.T) {
	for _, tc := range []struct {
		name string
		mem  memory
		want string
	}{
		{"below the floor", memory{free: 2 * gb}, "2.0 GB free, at least 6.0 GB needed"},
		{"unreadable", memory{err: errors.New("no reading")}, "read free memory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, nil)
			*r.memory = tc.mem
			if _, err := r.prepare(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Prepare = %v, want %q", err, tc.want)
			}
			if strings.Contains(r.requests(), "/api/generate") {
				t.Errorf("a model was loaded anyway; requests:\n%s", r.requests())
			}
			r.assertRefused(tc.want)
			if tc.mem.err == nil {
				r.assertRefused("needed. Close programs that use a lot of memory, then try again.")
			}
		})
	}
}

// A model loaded in the Ollama app's own server is a warning, not a refusal.
func TestModelInOllamaAppIsAWarning(t *testing.T) {
	for _, tc := range []struct {
		name   string
		loaded []string
		down   bool
		want   string
	}{
		{name: "app has a model loaded", loaded: []string{"llama3:8b"}, want: "The Ollama app has llama3:8b loaded"},
		{name: "app has nothing loaded"},
		{name: "app not running", down: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t, nil)
			r.tray.load(tc.loaded...)
			if tc.down {
				r.tray.srv.Close()
			}
			r.mustPrepare()
			st := r.rt.Status(r.spec.ID)
			if st.State != Ready {
				t.Fatalf("status = %+v, want ready", st)
			}
			if tc.want == "" && st.Warning != "" || !strings.Contains(st.Warning, tc.want) {
				t.Errorf("warning = %q, want %q", st.Warning, tc.want)
			}
		})
	}
}

// A model that isn't downloaded is refused until Pull, which a click runs,
// downloads it.
func TestMissingModelIsDownloadedOnlyByPull(t *testing.T) {
	r := newRig(t, func(c *fakeConfig) { c.Models = nil })
	if _, err := r.prepare(); !errors.Is(err, ErrModelMissing) {
		t.Fatalf("Prepare = %v, want ErrModelMissing", err)
	}
	if strings.Contains(r.requests(), "/api/pull") {
		t.Fatal("Prepare downloaded the model without being asked")
	}
	if strings.Contains(r.requests(), "/api/generate") {
		t.Error("Prepare tried to load a model it had been told is missing")
	}
	r.assertRefused(model)
	if st := r.rt.Status(r.spec.ID); st.Code != CodeModelMissing {
		t.Errorf("code = %q, want %q", st.Code, CodeModelMissing)
	}

	var progress []PullProgress
	if err := r.rt.Pull(context.Background(), r.spec, func(p PullProgress) { progress = append(progress, p) }); err != nil {
		t.Fatalf("Pull: %v", err)
	}
	if len(progress) != 4 || progress[2].Completed != 100 || progress[2].Total != 100 {
		t.Errorf("progress = %+v", progress)
	}
	if st := r.rt.Status(r.spec.ID); st.State != Stopped {
		t.Errorf("status after the download = %+v, want stopped", st)
	}
	r.mu.Lock()
	downloading := slices.Contains(r.changes, Downloading)
	r.mu.Unlock()
	if !downloading {
		t.Error("the download was never reported as downloading")
	}
	r.timers.last(t) // the server Pull started stops when idle

	r.mustPrepare()
	if st := r.rt.Status(r.spec.ID); st.State != Ready {
		t.Errorf("status = %+v, want ready", st)
	}
}

func TestPullFailureIsReported(t *testing.T) {
	r := newRig(t, func(c *fakeConfig) { c.Models, c.PullError = nil, "disk full" })
	err := r.rt.Pull(context.Background(), r.spec, nil)
	if err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Fatalf("Pull = %v, want the server's error", err)
	}
	if st := r.rt.Status(r.spec.ID); st.State != Refused || st.Code != CodePullFailed || !strings.Contains(st.Reason, "disk full. Check the model name at ollama.com/library") {
		t.Errorf("status = %+v, want refused with the reason", st)
	}
}

// A server that exits while starting is refused with the last thing it said.
func TestServerThatExitsWhileStartingIsRefused(t *testing.T) {
	r := newRig(t, func(c *fakeConfig) { c.Exit = "Error: no GPU found" })
	if _, err := r.prepare(); err == nil || !strings.Contains(err.Error(), "Error: no GPU found") {
		t.Fatalf("Prepare = %v, want the server's last words", err)
	}
	r.assertRefused("Error: no GPU found")
}

// An Ollama already answering on the provider's port, as one a killed
// Flockdeck left running does, is not taken for our server, is named as an
// Ollama, and no server is started over it.
func TestPortInUseIsRefused(t *testing.T) {
	r := newRig(t, nil)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"version":"0.1"}`))
	}))
	defer other.Close()
	r.spec.Port = other.Listener.Addr().(*net.TCPAddr).Port
	_, err := r.prepare()
	if err == nil || !strings.Contains(err.Error(), "Ollama is already answering on port") {
		t.Fatalf("Prepare = %v, want the port refusal", err)
	}
	if n := r.starts(); n != 0 {
		t.Errorf("the server was started %d times over another program", n)
	}
}

// A program on the port that is not Ollama, so does not answer as one, is
// found before a server is started to fail there.
func TestPortHeldByAnotherProgramIsRefused(t *testing.T) {
	r := newRig(t, nil)
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	r.spec.Port = other.Listener.Addr().(*net.TCPAddr).Port
	if _, err := r.prepare(); err == nil || !strings.Contains(err.Error(), "already in use by another program") {
		t.Fatalf("Prepare = %v, want the port refusal", err)
	}
	if n := r.starts(); n != 0 {
		t.Errorf("the server was started %d times over another program", n)
	}
	r.assertRefused("already in use by another program")
}

// A server that ends partway through a download is a failed download, not a
// finished one, and the model is still missing.
// It says Ollama stopped and what it said, not a connection error.
func TestADownloadWhoseServerStopsHasFailed(t *testing.T) {
	r := newRig(t, func(c *fakeConfig) { c.Models = nil; c.PullCrash = true })
	err := r.rt.Pull(context.Background(), r.spec, nil)
	if err == nil || !strings.Contains(err.Error(), "invalid memory address") {
		t.Fatalf("Pull = %v, want Ollama's last words", err)
	}
	st := r.rt.Status(r.spec.ID)
	if st.State != Refused || st.Code != CodePullFailed || !strings.Contains(st.Reason, "during the download of qwen:test") || strings.Contains(st.Reason, "model name") {
		t.Fatalf("status %+v", st)
	}
}

// A download that ends with neither an error nor success, as from a server
// shutting down, has not finished.
func TestADownloadCutShortHasFailed(t *testing.T) {
	r := newRig(t, func(c *fakeConfig) { c.Models = nil; c.PullCut = true })
	err := r.rt.Pull(context.Background(), r.spec, nil)
	if err == nil || !strings.Contains(err.Error(), "stopped before the download") {
		t.Fatalf("Pull = %v, want it failed", err)
	}
	if st := r.rt.Status(r.spec.ID); st.State != Refused || st.Code != CodePullFailed {
		t.Fatalf("status %+v", st)
	}
}

// Close stops every server, whatever is using it, and nothing starts after.
func TestCloseStopsServers(t *testing.T) {
	r := newRig(t, nil)
	r.mustPrepare()
	r.rt.Close()
	if r.answering() {
		t.Error("the server still answers after Close")
	}
	if _, err := r.prepare(); err == nil {
		t.Error("Prepare worked after Close")
	}
}

func TestNotInstalledIsRefused(t *testing.T) {
	r := newRig(t, nil)
	installed := r.rt.opts.Program
	r.rt.opts.Program = func() (string, error) { return "", ErrNotInstalled }
	if _, err := r.prepare(); err == nil || err.Error() != "Ollama is not installed" {
		t.Fatalf("Prepare = %v, want %q", err, "Ollama is not installed")
	}
	r.assertRefused("Ollama is not installed. Install it from ollama.com. Flockdeck looks for it again at the next Test or session, with no restart.")
	// As the text says: once it is installed, the next start finds it.
	r.rt.opts.Program = installed
	if _, err := r.prepare(); err != nil {
		t.Fatalf("Prepare once installed = %v", err)
	}
}

// Find looks on PATH, then where the Windows installer puts Ollama.
func TestFindLooksOnPathThenInLocalAppData(t *testing.T) {
	exe := "ollama"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	place := func(t *testing.T, dir string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, exe)
		if err := os.WriteFile(path, []byte("fake"), 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	empty := t.TempDir()

	t.Run("on PATH", func(t *testing.T) {
		dir := t.TempDir()
		want := place(t, dir)
		t.Setenv("PATH", dir)
		t.Setenv("LOCALAPPDATA", empty)
		if got, err := Find(); err != nil || !samePath(got, want) {
			t.Errorf("Find = %q, %v, want %q", got, err, want)
		}
	})
	t.Run("in LOCALAPPDATA", func(t *testing.T) {
		if runtime.GOOS != "windows" {
			t.Skip("the installer's folder is a Windows place")
		}
		local := t.TempDir()
		want := place(t, filepath.Join(local, "Programs", "Ollama"))
		t.Setenv("PATH", empty)
		t.Setenv("LOCALAPPDATA", local)
		if got, err := Find(); err != nil || !samePath(got, want) {
			t.Errorf("Find = %q, %v, want %q", got, err, want)
		}
	})
	t.Run("nowhere", func(t *testing.T) {
		t.Setenv("PATH", empty)
		t.Setenv("LOCALAPPDATA", empty)
		if _, err := Find(); !errors.Is(err, ErrNotInstalled) {
			t.Errorf("Find = %v, want ErrNotInstalled", err)
		}
	})
}

func samePath(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// Two providers cannot share a port while one of them runs a server there.
func TestProvidersCannotShareAPort(t *testing.T) {
	r := newRig(t, nil)
	r.mustPrepare()
	other := r.spec
	other.ID = "other"
	if _, err := r.rt.Prepare(context.Background(), other); err == nil || !strings.Contains(err.Error(), "in use by the Ollama provider local") {
		t.Fatalf("Prepare = %v, want the shared-port refusal", err)
	}
}

// Changed settings restart an idle server, and are refused while sessions
// still use the old one.
func TestChangedSettingsNeedTheServerFree(t *testing.T) {
	r := newRig(t, nil)
	r.mustPrepare()
	changed := r.spec
	changed.ContextLength = 32768
	if _, err := r.rt.Prepare(context.Background(), changed); err == nil || !strings.Contains(err.Error(), "earlier settings") {
		t.Fatalf("Prepare = %v, want the busy refusal", err)
	}
	r.rt.Release(r.spec)
	r.spec = changed
	r.mustPrepare()
	if got := r.serverEnv()["OLLAMA_CONTEXT_LENGTH"]; got != "32768" {
		t.Errorf("restarted server has context %s, want 32768", got)
	}
	if n := r.starts(); n != 2 {
		t.Errorf("the server was started %d times, want 2", n)
	}
}

// A download holds the server only while it starts: a start meanwhile is
// refused at once as downloading, and Close does not wait for the download.
func TestADownloadDoesNotHoldStartsOrClose(t *testing.T) {
	r := newRig(t, func(c *fakeConfig) { c.Models = nil })
	going, finish := make(chan struct{}), make(chan struct{})
	pulled := make(chan error, 1)
	go func() {
		var once sync.Once
		pulled <- r.rt.Pull(context.Background(), r.spec, func(PullProgress) {
			once.Do(func() { close(going); <-finish })
		})
	}()
	<-going
	started := time.Now()
	if _, err := r.prepare(); !errors.Is(err, ErrDownloading) {
		t.Errorf("Prepare during the download = %v, want ErrDownloading", err)
	}
	r.rt.Close()
	if waited := time.Since(started); waited > 5*time.Second {
		t.Errorf("Prepare and Close waited %s for the download", waited)
	}
	if r.answering() {
		t.Error("Close left the server running")
	}
	close(finish)
	select {
	case <-pulled:
	case <-time.After(10 * time.Second):
		t.Error("the download did not end after Close")
	}
}

// A start waiting for the server gives up when its context ends.
func TestAStartWaitingForTheServerGivesUp(t *testing.T) {
	r := newRig(t, nil)
	release, err := r.rt.hold(context.Background(), r.spec)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := r.rt.Prepare(ctx, r.spec); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Prepare = %v, want it to give up", err)
	}
}

// TestAServerThatStopsUnderItsSessionsStartsAgain covers Ollama crashing or
// being stopped mid-turn: its sessions failed every turn after, and the
// status said only "Ollama stopped (exit status 1)".
func TestAServerThatStopsUnderItsSessionsStartsAgain(t *testing.T) {
	r := newRig(t, nil)
	r.mustPrepare()
	kill := func() {
		if err := r.rt.running(r.spec.ID).Kill(); err != nil {
			t.Fatal(err)
		}
	}
	until := func(what string, ok func(Status) bool) Status {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			if st := r.rt.Status(r.spec.ID); ok(st) {
				return st
			}
		}
		t.Fatalf("%s: status %+v", what, r.rt.Status(r.spec.ID))
		return Status{}
	}
	kill()
	until("noticed", func(st Status) bool { return st.State != Ready || r.starts() == 2 })
	until("started again", func(st Status) bool { return st.State == Ready && r.starts() == 2 })
	if !r.answering() || r.starts() != 2 {
		t.Fatalf("answering %v, starts %d", r.answering(), r.starts())
	}
	// Stopping again at once is not met by starting it over and over.
	kill()
	st := until("refused", func(st Status) bool { return st.State == Refused })
	if !strings.Contains(st.Reason, "Ollama stopped by itself") || !strings.Contains(st.Reason, "again within a minute") || r.starts() != 2 {
		t.Fatalf("status %+v after %d starts", st, r.starts())
	}
}

// TestADownloadIsWeighedBeforeItComesDown covers a model the disk has no
// room for and one bigger than the GPU: each downloaded many gigabytes
// before failing, the second only at its first session.
func TestADownloadIsWeighedBeforeItComesDown(t *testing.T) {
	t.Run("disk", func(t *testing.T) {
		r := newRig(t, func(c *fakeConfig) { c.Models, c.PullTotal = nil, 18*gb })
		r.disk = 5 * gb
		err := r.rt.Pull(context.Background(), r.spec, nil)
		st := r.rt.Status(r.spec.ID)
		if !errors.Is(err, ErrNoDiskSpace) || st.State != Refused || !strings.Contains(st.Reason, "needs about 11.8 GB more") || !strings.Contains(st.Reason, "has 5.0 GB free. Free some space on that disk") {
			t.Fatalf("Pull = %v, status %+v", err, st)
		}
	})
	gpu := func(total string) string {
		return `time=2026-12-15T10:00:00.000Z level=INFO source=types.go:130 msg="inference compute" id=GPU-1 library=cuda name="NVIDIA" total="` + total + `" available="7.0 GiB"`
	}
	t.Run("gpu", func(t *testing.T) {
		r := newRig(t, func(c *fakeConfig) { c.Models, c.PullTotal, c.Says = nil, 18*gb, []string{gpu("8.0 GiB")} })
		err := r.rt.Pull(context.Background(), r.spec, nil)
		st := r.rt.Status(r.spec.ID)
		if !errors.Is(err, ErrTooBig) || st.Code != CodeNoGPUFit || !strings.Contains(st.Reason, "is about 18.0 GB, more than this machine's 8.0 GB of GPU memory") || !strings.Contains(st.Reason, "Choose a smaller model") {
			t.Fatalf("Pull = %v, status %+v", err, st)
		}
	})
	t.Run("fits", func(t *testing.T) {
		r := newRig(t, func(c *fakeConfig) { c.Models, c.PullTotal, c.Says = nil, 18*gb, []string{gpu("24.0 GiB")} })
		if err := r.rt.Pull(context.Background(), r.spec, nil); err != nil {
			t.Fatalf("Pull = %v", err)
		}
	})
}

// TestADownloadCanBeCancelled: a download of many gigabytes could not be
// stopped short of quitting Flockdeck.
func TestADownloadCanBePaused(t *testing.T) {
	r := newRig(t, func(c *fakeConfig) { c.Models, c.PullHold = nil, true })
	if err := r.rt.CancelPull(r.spec.ID); !errors.Is(err, ErrNotDownloading) {
		t.Fatalf("cancel with none: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- r.rt.Pull(context.Background(), r.spec, nil) }()
	for end := time.Now().Add(30 * time.Second); r.rt.Status(r.spec.ID).Completed == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("never downloading: %+v", r.rt.Status(r.spec.ID))
		}
	}
	if err := r.rt.CancelPull(r.spec.ID); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("a cancelled download is no failure: %v", err)
	}
	st := r.rt.Status(r.spec.ID)
	if st.State != Refused || st.Code != CodeModelMissing || !strings.Contains(st.Reason, "is paused. What came down is kept, so Download model goes on from there.") {
		t.Fatalf("status %+v", st)
	}
}

func TestAFullDiskDuringADownloadSaysSo(t *testing.T) {
	r := newRig(t, func(c *fakeConfig) {
		c.Models, c.PullError = nil, "write C:\\Users\\x\\.ollama\\models\\blobs\\sha256-abc-partial: There is not enough space on the disk."
	})
	_ = r.rt.Pull(context.Background(), r.spec, nil)
	if st := r.rt.Status(r.spec.ID); st.Code != CodePullFailed || !strings.Contains(st.Reason, "is full, so the download of "+model+" stopped") || strings.Contains(st.Reason, "Check the model name") {
		t.Fatalf("status %+v", st)
	}
}
