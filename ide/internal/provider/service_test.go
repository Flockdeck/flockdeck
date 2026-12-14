package provider_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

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
	s, err := provider.New(filestore.In(dir), httpprobe.New(), provider.OllamaNotBuilt{})
	if err != nil {
		t.Fatal(err)
	}
	return s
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
	base, err := s.Prepare(context.Background(), p)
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
	_, err = s.Prepare(context.Background(), p)
	if !errors.As(err, &coded) || coded.Message != "Service is not reachable at "+srv.URL+". Check that its server is running." {
		t.Fatalf("a server that is gone: %v", err)
	}
}

func TestOllamaIsRefusedUntilFlockdeckCanRunIt(t *testing.T) {
	s := open(t, t.TempDir())
	p, err := s.Set(proto.ProviderSetParams{Provider: proto.Provider{Name: "Local", Kind: proto.ProviderOllama, Model: "qwen"}})
	if err != nil {
		t.Fatal(err)
	}
	var coded *proto.Error
	if _, err := s.Prepare(context.Background(), p); !errors.As(err, &coded) || coded.Message != "Ollama support is not built yet" {
		t.Errorf("prepare: %v", err)
	}
	if base, err := s.Prepare(context.Background(), provider.Anthropic()); base != "" || err != nil {
		t.Errorf("Anthropic: %q %v", base, err)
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
