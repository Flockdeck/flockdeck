package provider_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/api"
	"github.com/jmwri/flockdeck/ide/internal/id"
	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/ide/internal/provider/filestore"
	"github.com/jmwri/flockdeck/ide/internal/provider/httpprobe"
	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

const secret = "sk-test-0123456789abcdefghijkl"

func open(t *testing.T, dir string) *provider.Service {
	t.Helper()
	return openWith(t, provider.Options{Store: filestore.In(dir)})
}

// openWith opens a service with o, with an HTTP probe and a fake Ollama
// runtime unless o has its own.
func openWith(t *testing.T, o provider.Options) *provider.Service {
	t.Helper()
	if o.Probe == nil {
		o.Probe = httpprobe.New()
	}
	if o.Ollama == nil {
		o.Ollama = &fakeOllama{}
	}
	s, err := provider.New(o)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// fakeOllama is a runtime that runs servers: it is ready once something has
// been downloaded, and says it is not otherwise.
type fakeOllama struct{ downloaded, forgot []string }

func (f *fakeOllama) Prepare(_ context.Context, p provider.Provider, _ string) (string, error) {
	if len(f.downloaded) == 0 {
		return "", &proto.Error{Code: proto.CodeUnavailable, Message: p.Model + " is not downloaded"}
	}
	return p.Address(), nil
}

func (f *fakeOllama) Release(provider.Provider) {}

func (f *fakeOllama) Forget(p provider.Provider) { f.forgot = append(f.forgot, p.ID) }

func (f *fakeOllama) Status(p provider.Provider) proto.ProviderStatus {
	if len(f.downloaded) == 0 {
		return proto.ProviderStatus{State: proto.ProviderRefused, Reason: p.Model + " is not downloaded"}
	}
	return proto.ProviderStatus{State: proto.ProviderReady, VRAM: 18 << 30}
}

func (f *fakeOllama) Download(p provider.Provider) error {
	f.downloaded = append(f.downloaded, p.Model)
	return nil
}

func (f *fakeOllama) CancelDownload(p provider.Provider) error {
	if len(f.downloaded) == 0 {
		// As the Ollama runtime says it.
		return api.Errorf(proto.CodeConflict, "%s is not being downloaded", p.Model)
	}
	f.downloaded = f.downloaded[:len(f.downloaded)-1]
	return nil
}

func service(base string) proto.Provider {
	return proto.Provider{Name: "Service", Kind: proto.ProviderCustom, BaseURL: base, Model: "qwen"}
}

// A token is kept on disk, survives an edit that leaves it empty, goes with
// ClearToken, and is in nothing the API returns.
func TestAProvidersTokenGoesInAndNeverComesOut(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	added, err := s.Set(proto.ProviderSetParams{Provider: service("https://example.test"), Token: secret})
	if err != nil {
		t.Fatal(err)
	}
	edit := added.View()
	edit.Model = "qwen-big"
	if _, err := s.Set(proto.ProviderSetParams{Provider: edit}); err != nil {
		t.Fatal(err)
	}
	again := open(t, dir)
	kept, err := again.Find(added.ID)
	if err != nil || kept.Token != secret || kept.Model != "qwen-big" {
		t.Fatalf("after an edit and a reopen: %+v %v", kept, err)
	}
	list, _ := json.Marshal(again.List())
	if strings.Contains(string(list), secret) || !strings.Contains(string(list), `"hasToken":true`) {
		t.Fatalf("list %s", list)
	}
	if got := again.List().Providers[0]; got.ID != provider.DefaultID {
		t.Errorf("the built-in provider is not first: %+v", got)
	}
	if _, err := again.Set(proto.ProviderSetParams{Provider: edit, ClearToken: true}); err != nil {
		t.Fatal(err)
	}
	if kept, _ := again.Find(added.ID); kept.Token != "" {
		t.Error("the token was not cleared")
	}
}

// A kept token was given for one server: an edit that sends requests
// elsewhere, by its address, its models address or its kind, or that changes
// its variables, drops it unless the token is given again. A change of path on the same server
// keeps it.
func TestAKeptTokenIsNotSentToAnotherServer(t *testing.T) {
	s := open(t, t.TempDir())
	add := func() proto.Provider {
		t.Helper()
		v := service("https://example.test")
		v.Name = id.New(6)
		p, err := s.Set(proto.ProviderSetParams{Provider: v, Token: secret})
		if err != nil {
			t.Fatal(err)
		}
		return p.View()
	}
	tokenAfter := func(change func(*proto.Provider), token string) string {
		t.Helper()
		v := add()
		change(&v)
		p, err := s.Set(proto.ProviderSetParams{Provider: v, Token: token})
		if err != nil {
			t.Fatal(err)
		}
		return p.Token
	}
	for name, change := range map[string]func(*proto.Provider){
		"another host":            func(v *proto.Provider) { v.BaseURL = "https://elsewhere.test" },
		"another port":            func(v *proto.Provider) { v.BaseURL = "https://example.test:8443" },
		"plain http":              func(v *proto.Provider) { v.BaseURL = "http://example.test" },
		"models listed elsewhere": func(v *proto.Provider) { v.ModelsURL = "https://elsewhere.test/models" },
		"another kind":            func(v *proto.Provider) { v.Kind, v.BaseURL = proto.ProviderOllama, "" },
		"other variables":         func(v *proto.Provider) { v.Env = []proto.EnvPair{{Name: "API_TIMEOUT_MS", Value: "60000"}} },
	} {
		if got := tokenAfter(change, ""); got != "" {
			t.Errorf("%s: the token was kept", name)
		}
		if got := tokenAfter(change, "new-token"); got != "new-token" {
			t.Errorf("%s: the token given again was not kept: %q", name, got)
		}
	}
	for name, change := range map[string]func(*proto.Provider){
		"another path":            func(v *proto.Provider) { v.BaseURL = "https://example.test/api" },
		"models on the same host": func(v *proto.Provider) { v.ModelsURL = "https://example.test/models" },
		"another model":           func(v *proto.Provider) { v.Model = "qwen-big" },
	} {
		if got := tokenAfter(change, ""); got != secret {
			t.Errorf("%s: the token was dropped", name)
		}
	}
}

func TestProvidersAreNamedOnceAndTheBuiltInOneIsFixed(t *testing.T) {
	s := open(t, t.TempDir())
	if _, err := s.Set(proto.ProviderSetParams{Provider: service("https://a.test")}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Set(proto.ProviderSetParams{Provider: service("https://b.test")}); err == nil {
		t.Error("two providers were given one name")
	}
	anthropic := service("https://a.test")
	anthropic.Name = "anthropic"
	if _, err := s.Set(proto.ProviderSetParams{Provider: anthropic}); err == nil {
		t.Error("a provider took the built-in one's name")
	}
	builtIn := service("https://a.test")
	builtIn.ID = provider.DefaultID
	if _, err := s.Set(proto.ProviderSetParams{Provider: builtIn}); err == nil {
		t.Error("the built-in provider was changed")
	}
	if _, err := s.Remove(provider.DefaultID); err == nil {
		t.Error("the built-in provider was removed")
	}
	found, err := s.Lookup("SERVICE")
	if err != nil || found.Name != "Service" {
		t.Errorf("lookup by name: %+v %v", found, err)
	}
}

// A service is only asked whether it answers: a session on one that does not
// is refused with a reason, and one that refuses the token says so.
func TestPrepareRefusesAServiceThatDoesNotAnswer(t *testing.T) {
	var auth string
	refuse := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		if refuse {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.NotFound(w, r) // no models list, but there
	}))
	s := open(t, t.TempDir())
	p, err := s.Set(proto.ProviderSetParams{Provider: service(srv.URL), Token: secret})
	if err != nil {
		t.Fatal(err)
	}
	base, err := s.Prepare(context.Background(), p, "")
	if err != nil || base != srv.URL || auth != "Bearer "+secret {
		t.Fatalf("prepare: %q %v, sent %q", base, err, auth)
	}
	refuse = true
	err = s.Test(context.Background(), p.ID)
	var coded *proto.Error
	if !errors.As(err, &coded) || !strings.Contains(coded.Message, "refused the token") {
		t.Fatalf("a refused token: %v", err)
	}
	srv.Close()
	_, err = s.Prepare(context.Background(), p, "")
	if !errors.As(err, &coded) || coded.Message != "Service is not reachable at "+srv.URL+". Check that its server is running." {
		t.Fatalf("a server that is gone: %v", err)
	}
}

// An Ollama provider goes through its runtime, which has a status and
// downloads; a service has neither, and Anthropic needs nothing readied.
func TestOllamaGoesThroughTheRuntimeThatRunsIt(t *testing.T) {
	ollama := &fakeOllama{}
	s := openWith(t, provider.Options{Store: filestore.In(t.TempDir()), Ollama: ollama})
	local, err := s.Set(proto.ProviderSetParams{Provider: proto.Provider{Name: "Local", Kind: proto.ProviderOllama, Model: "qwen"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Prepare(context.Background(), local, ""); err == nil {
		t.Fatal("prepared a model that is not downloaded")
	}
	if st, err := s.Status(local.ID); err != nil || st.ID != local.ID || st.State != proto.ProviderRefused {
		t.Errorf("status before the download: %+v %v", st, err)
	}
	if err := s.Download(local.ID); err != nil || len(ollama.downloaded) != 1 || ollama.downloaded[0] != "qwen" {
		t.Fatalf("download: %v %v", err, ollama.downloaded)
	}
	if base, err := s.Prepare(context.Background(), local, ""); err != nil || base != "http://127.0.0.1:11435" {
		t.Errorf("prepare after the download: %q %v", base, err)
	}
	if st, _ := s.Status(local.ID); st.State != proto.ProviderReady {
		t.Errorf("status after the download: %+v", st)
	}

	svc, err := s.Set(proto.ProviderSetParams{Provider: service("https://example.test")})
	if err != nil {
		t.Fatal(err)
	}
	if st, err := s.Status(svc.ID); err != nil || st.State != "" {
		t.Errorf("a service has a state: %+v %v", st, err)
	}
	if err := s.Download(svc.ID); err == nil {
		t.Error("downloaded a service's model")
	}
	if base, err := s.Prepare(context.Background(), provider.Anthropic(), ""); base != "" || err != nil {
		t.Errorf("Anthropic: %q %v", base, err)
	}
}

// A provider a project or role names can't be removed, and the refusal says
// which use it.
func TestAProviderInUseIsNotRemoved(t *testing.T) {
	var named []string
	s := openWith(t, provider.Options{Store: filestore.In(t.TempDir()), NamedBy: func(string) []string { return named }})
	p, err := s.Set(proto.ProviderSetParams{Provider: service("https://example.test")})
	if err != nil {
		t.Fatal(err)
	}
	named = []string{"the project orchard", "the role Reviewer"}
	var coded *proto.Error
	if _, err := s.Remove(p.ID); !errors.As(err, &coded) || coded.Code != proto.CodeConflict ||
		coded.Message != "Service is used by the project orchard and the role Reviewer. Choose another provider for them first." {
		t.Fatalf("remove in use: %v", err)
	}
	if _, err := s.Find(p.ID); err != nil {
		t.Fatal("the refused removal removed it")
	}
	named = nil
	if _, err := s.Remove(p.ID); err != nil {
		t.Fatalf("remove once free: %v", err)
	}
}

func TestNamedByListsTheProjectsAndRolesOnAProvider(t *testing.T) {
	got := provider.NamedBy("local",
		[]proto.Project{{Name: "orchard", Provider: "local"}, {Name: "other", Provider: ""}},
		[]proto.AgentRole{{Name: "Reviewer", Provider: "local"}, {Name: "Tester", Provider: "svc"}})
	if strings.Join(got, "; ") != "the project orchard; the role Reviewer" {
		t.Errorf("NamedBy = %q", got)
	}
}

func TestModelsAreReadThroughTheHost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"qwen"},{"id":"glm"}]}`))
	}))
	defer srv.Close()
	s := open(t, t.TempDir())
	p, err := s.Set(proto.ProviderSetParams{Provider: service(srv.URL)})
	if err != nil {
		t.Fatal(err)
	}
	models, err := s.Models(context.Background(), p.ID)
	if err != nil || strings.Join(models, ",") != "glm,qwen" {
		t.Errorf("models %v %v", models, err)
	}
}

// refusingRuntime refuses every start with a reason the user can fix.
type refusingRuntime struct{}

func (refusingRuntime) Prepare(context.Context, provider.Provider, string) (string, error) {
	return "", &provider.Refusal{Why: "Ollama is not installed on this machine", Fix: "Get it from ollama.com"}
}

func (refusingRuntime) Release(provider.Provider) {}

// A runtime's refusal reaches Test's caller as a coded error with its fix,
// not as an internal error the API words "something went wrong".
func TestATestTheRuntimeRefusesSaysWhatFixesIt(t *testing.T) {
	s := openWith(t, provider.Options{Store: filestore.In(t.TempDir()), Ollama: refusingRuntime{}})
	p, err := s.Set(proto.ProviderSetParams{Provider: proto.Provider{Name: "Local", Kind: proto.ProviderOllama, Model: "qwen"}})
	if err != nil {
		t.Fatal(err)
	}
	err = s.Test(context.Background(), p.ID)
	var coded *proto.Error
	if !errors.As(err, &coded) || coded.Code != proto.CodeUnavailable || coded.Message != "Ollama is not installed on this machine. Get it from ollama.com, then test it again." {
		t.Fatalf("test: %#v", err)
	}
}

// The runtime that ran a provider's server lets go of it when the provider
// is removed, or becomes another kind, and not on an edit of its settings.
func TestARemovedProviderIsForgottenByItsRuntime(t *testing.T) {
	ollama := &fakeOllama{}
	s := openWith(t, provider.Options{Store: filestore.In(t.TempDir()), Ollama: ollama})
	add := func(name string) provider.Provider {
		t.Helper()
		p, err := s.Set(proto.ProviderSetParams{Provider: proto.Provider{Name: name, Kind: proto.ProviderOllama, Model: "qwen"}})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	removed, changed := add("Removed"), add("Changed")
	edit := changed.View()
	edit.Model = "qwen-big"
	if _, err := s.Set(proto.ProviderSetParams{Provider: edit}); err != nil {
		t.Fatal(err)
	}
	if len(ollama.forgot) != 0 {
		t.Fatalf("an edit forgot %v", ollama.forgot)
	}
	if _, err := s.Remove(removed.ID); err != nil {
		t.Fatal(err)
	}
	edit.Kind, edit.BaseURL = proto.ProviderCustom, "https://example.test"
	if _, err := s.Set(proto.ProviderSetParams{Provider: edit}); err != nil {
		t.Fatal(err)
	}
	if want := []string{removed.ID, changed.ID}; !slices.Equal(ollama.forgot, want) {
		t.Errorf("forgot %v, want %v", ollama.forgot, want)
	}
}

// failingRuntime fails every start with what went wrong.
type failingRuntime struct{ said string }

func (f failingRuntime) Prepare(context.Context, provider.Provider, string) (string, error) {
	return "", errors.New(f.said)
}

func (failingRuntime) Release(provider.Provider) {}

// A start that fails without a refusal reaches Test's caller with what went
// wrong, as it reaches a session start, not as "something went wrong".
func TestATestThatFailsSaysWhatWentWrong(t *testing.T) {
	s := openWith(t, provider.Options{Store: filestore.In(t.TempDir()), Ollama: failingRuntime{"port 11434 is already in use by another program. Choose another port for this provider in Settings > Providers"}})
	p, err := s.Set(proto.ProviderSetParams{Provider: proto.Provider{Name: "Local", Kind: proto.ProviderOllama, Model: "qwen"}})
	if err != nil {
		t.Fatal(err)
	}
	err = s.Test(context.Background(), p.ID)
	want := "Local could not be made ready: port 11434 is already in use by another program. Choose another port for this provider in Settings > Providers. Then test it again."
	var coded *proto.Error
	if !errors.As(err, &coded) || coded.Code != proto.CodeUnavailable || coded.Message != want {
		t.Fatalf("test: %#v", err)
	}
	// A path under the home folder is said from ~, as a status says it.
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder")
	}
	s = openWith(t, provider.Options{Store: filestore.In(t.TempDir()), Ollama: failingRuntime{"could not start ollama: fork/exec " + filepath.Join(home, "bin", "ollama") + ": bad file"}})
	if p, err = s.Set(proto.ProviderSetParams{Provider: proto.Provider{Name: "Local", Kind: proto.ProviderOllama, Model: "qwen"}}); err != nil {
		t.Fatal(err)
	}
	if err = s.Test(context.Background(), p.ID); err == nil || strings.Contains(err.Error(), home) {
		t.Errorf("the home folder is named: %v", err)
	}
}
