package ollama

import (
	"context"
	"errors"
	"net"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/proto"
)

// adapter is the rig's runtime as the provider package sees it, with every
// status it reports.
type adapter struct {
	*Providers
	p provider.Provider

	mu      sync.Mutex
	changes []proto.ProviderStatus
}

func newAdapter(r *rig) *adapter {
	a := &adapter{p: provider.Provider{ID: r.spec.ID, Name: "Local", Kind: proto.ProviderOllama, Model: r.spec.Model, Port: r.spec.Port}}
	a.Providers = ForProviders(r.opts, r.notes, func(st proto.ProviderStatus) {
		a.mu.Lock()
		a.changes = append(a.changes, st)
		a.mu.Unlock()
	}, nil)
	r.t.Cleanup(a.Close)
	return a
}

// downloaded waits for the running download to end.
func (a *adapter) downloaded(t *testing.T) {
	t.Helper()
	done := a.downloadDone(a.p.ID)
	if done == nil {
		t.Fatal("no download is running")
	}
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the download did not end")
	}
}

var _ provider.Server = (*Providers)(nil)

func TestSpecOfCarriesTheProvidersSettings(t *testing.T) {
	p := provider.Provider{
		ID: "local", Kind: proto.ProviderOllama, Model: "qwen", ContextLength: 32768, KVCacheType: "f16",
		Parallel: 2, IdleTimeout: "90s", Port: 11500,
	}
	want := Spec{ID: "local", Model: "qwen", ContextLength: 32768, KVCacheType: "f16", Parallel: 2, IdleTimeout: 90 * time.Second, Port: 11500}
	if got := SpecOf(p); got != want {
		t.Errorf("SpecOf = %+v, want %+v", got, want)
	}
}

// A session start hears what to do about a missing model, and the click
// downloads it while the status says how far it has got; then the session
// starts and the status carries the model's GPU memory.
func TestTheDownloadButtonMakesAMissingModelReady(t *testing.T) {
	r := newRig(t, func(c *fakeConfig) { c.Models = nil })
	a := newAdapter(r)

	_, err := a.Prepare(context.Background(), a.p, "")
	var refused *provider.Refusal
	if !errors.As(err, &refused) || refused.Why != model+" is not downloaded" || refused.Fix != "Download it on the Providers page in Settings" {
		t.Fatalf("Prepare = %v", err)
	}
	if st := a.Status(a.p); st.ID != a.p.ID || st.State != proto.ProviderRefused || st.Code != proto.ProviderModelMissing {
		t.Errorf("status = %+v, want refused", st)
	}
	// A model the session named, which the button would not download, is
	// pointed at Ollama itself.
	if _, err := a.Prepare(context.Background(), a.p, "qwen-big"); !errors.As(err, &refused) || refused.Why != "qwen-big is not downloaded" || !strings.Contains(refused.Fix, "ollama pull qwen-big") {
		t.Fatalf("Prepare of the session's model = %v", err)
	}

	if err := a.Download(a.p); err != nil {
		t.Fatal(err)
	}
	a.downloaded(t)
	if st := a.Status(a.p); st.State != proto.ProviderStopped {
		t.Errorf("status after the download = %+v, want stopped", st)
	}
	var progress bool
	a.mu.Lock()
	for _, c := range a.changes {
		progress = progress || (c.State == proto.ProviderDownloading && c.Total == 100 && c.Completed == 100)
	}
	a.mu.Unlock()
	if !progress {
		t.Errorf("no downloading status with its progress: %+v", a.changes)
	}

	if _, err := a.Prepare(context.Background(), a.p, ""); err != nil {
		t.Fatalf("Prepare after the download: %v", err)
	}
	if st := a.Status(a.p); st.State != proto.ProviderReady || st.VRAM != 18*gb {
		t.Errorf("status = %+v, want ready with its VRAM", st)
	}
	a.Release(a.p)
}

// stoppedDuring is the notes folder of a host stopped during a download.
func stoppedDuring(t *testing.T) string {
	t.Helper()
	r := newRig(t, func(c *fakeConfig) { c.Models = nil; c.PullHold = true })
	a := newAdapter(r)
	if err := a.Download(a.p); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(30 * time.Second); a.Status(a.p).State != proto.ProviderDownloading; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the download did not start")
		}
	}
	done := a.downloadDone(a.p.ID)
	a.Close()
	<-done
	return r.notes
}

// A download the host stopped during, as an update stops it, is gone on
// with by the next host until it ends; one whose provider has another model
// by then is not.
func TestADownloadAHostStoppedDuringGoesOn(t *testing.T) {
	notes := stoppedDuring(t)
	r := newRig(t, func(c *fakeConfig) { c.Models = nil })
	r.notes = notes
	a := newAdapter(r)
	a.Resume(func(string) (provider.Provider, error) { return a.p, nil })
	a.downloaded(t)
	if st := a.Status(a.p); st.State != proto.ProviderStopped {
		t.Errorf("after going on with it: %+v", st)
	}
	if left, _ := filepath.Glob(filepath.Join(notes, "*")); len(left) != 0 {
		t.Errorf("notes left once it finished: %v", left)
	}

	notes = stoppedDuring(t)
	r = newRig(t, func(c *fakeConfig) { c.Models = nil })
	r.notes = notes
	b := newAdapter(r)
	changed := b.p
	changed.Model = "other:test"
	b.Resume(func(string) (provider.Provider, error) { return changed, nil })
	if b.downloadDone(b.p.ID) != nil {
		t.Error("a download of a model the provider no longer has went on")
	}
	if left, _ := filepath.Glob(filepath.Join(notes, "*")); len(left) != 0 {
		t.Errorf("notes left: %v", left)
	}
}

func TestASecondDownloadWaitsForTheFirst(t *testing.T) {
	r := newRig(t, func(c *fakeConfig) { c.Models = nil })
	a := newAdapter(r)
	a.mu.Lock() // holds the first download at its first status
	if err := a.Download(a.p); err != nil {
		t.Fatal(err)
	}
	err := a.Download(a.p)
	a.mu.Unlock()
	if err == nil || !strings.Contains(err.Error(), "already being downloaded") {
		t.Errorf("second Download = %v", err)
	}
	a.downloaded(t)
	if err := a.Download(a.p); err != nil {
		t.Fatalf("a download after the first ended: %v", err)
	}
	a.downloaded(t)
}

func TestOllamaNotInstalledSaysSo(t *testing.T) {
	r := newRig(t, nil)
	r.opts.Program = func() (string, error) { return "", ErrNotInstalled }
	a := newAdapter(r)
	_, err := a.Prepare(context.Background(), a.p, "")
	if err == nil || !strings.Contains(err.Error(), "Ollama is not installed on this machine. Get it from ollama.com") {
		t.Errorf("Prepare = %v", err)
	}
}

// A server that cannot be made ready for a reason of Go's own, such as a
// connection refused, is said in plain words, not Go's text and the URL.
func TestARefusalOfGosOwnIsSaidPlainly(t *testing.T) {
	err := &url.Error{Op: "Get", URL: "http://127.0.0.1:11434/api/tags", Err: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}}
	var pe *proto.Error
	if !errors.As(refusal(provider.Provider{Model: "qwen"}, "qwen", err), &pe) {
		t.Fatal("not a coded error")
	}
	got := pe.Message
	want := "127.0.0.1:11434 refused the connection. Check that it is running and the address is right, then try again."
	if got != want {
		t.Errorf("refusal = %q, want %q", got, want)
	}
}

// A provider removed during its download ends the download, which is not
// gone on with by the next host, and its server stops without waiting out
// the idle timeout.
func TestARemovedProviderEndsItsDownloadAndServer(t *testing.T) {
	r := newRig(t, func(c *fakeConfig) { c.Models = nil; c.PullHold = true })
	a := newAdapter(r)
	if err := a.Download(a.p); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(30 * time.Second); a.Status(a.p).State != proto.ProviderDownloading; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the download did not start")
		}
	}
	a.Forget(a.p)
	a.downloaded(t)
	if left, _ := filepath.Glob(filepath.Join(r.notes, "*")); len(left) != 0 {
		t.Errorf("notes left for the next host: %v", left)
	}
	r.timers.last(t).f()
	if r.answering() {
		t.Error("the removed provider's server still answers")
	}
}
