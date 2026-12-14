package httpprobe

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"github.com/jmwri/flockdeck/ide/internal/provider"
	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func TestReachTellsAnswersFromRefusalsAndFailures(t *testing.T) {
	status := http.StatusNotFound
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if status == http.StatusFound {
			http.Redirect(w, r, "http://elsewhere.test/", status)
			return
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	p := New()
	for _, c := range []struct {
		status int
		want   func(error) bool
	}{
		{http.StatusNotFound, func(err error) bool { return err == nil }},
		// The token is not carried to another address.
		{http.StatusFound, func(err error) bool { return err == nil }},
		{http.StatusUnauthorized, func(err error) bool { return errors.Is(err, provider.ErrTokenRefused) }},
		{http.StatusBadGateway, func(err error) bool { return err != nil && !errors.Is(err, provider.ErrTokenRefused) }},
	} {
		status = c.status
		if err := p.Reach(context.Background(), srv.URL, "t"); !c.want(err) {
			t.Errorf("%d: %v", c.status, err)
		}
	}
}

// Both forms of model list are read: the Messages API's and Ollama's tags.
func TestModelsReadsEitherList(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"qwen3-coder"},{"id":"--bad"},{"id":"qwen3-coder"}]}`))
		case "/api/tags":
			_, _ = w.Write([]byte(`{"models":[{"name":"hf.co/unsloth/Qwen4-35B-A3B-GGUF:IQ4_XS"}]}`))
		default:
			_, _ = w.Write([]byte(`not json`))
		}
	}))
	defer srv.Close()
	p := New()
	if got, err := p.Models(context.Background(), srv.URL+"/v1/models", ""); err != nil || !slices.Equal(got, []string{"qwen3-coder"}) {
		t.Errorf("v1: %v %v", got, err)
	}
	if got, err := p.Models(context.Background(), srv.URL+"/api/tags", ""); err != nil || !slices.Equal(got, []string{"hf.co/unsloth/Qwen4-35B-A3B-GGUF:IQ4_XS"}) {
		t.Errorf("tags: %v %v", got, err)
	}
	if _, err := p.Models(context.Background(), srv.URL+"/other", ""); err == nil {
		t.Error("a page that is not a list was read as one")
	}
}
