package webui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jmwri/flockdeck/internal/testiso"
)

func TestMain(m *testing.M) { os.Exit(testiso.Main(m)) }

func get(h http.Handler, method, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func TestServesTheClient(t *testing.T) {
	h := handler(fstest.MapFS{
		"index.html":    {Data: []byte("<p>client</p>")},
		"assets/a-1.js": {Data: []byte("1")},
		".gitkeep":      {},
	})
	for _, c := range []struct {
		method, path string
		code         int
		body         string
	}{
		{"GET", "/", 200, "client"},
		{"GET", "/assets/a-1.js", 200, "1"},
		{"GET", "/assets/", 404, ""},
		{"GET", "/assets", 404, ""},
		{"GET", "/.gitkeep", 404, ""},
		{"GET", "/missing.js", 404, ""},
		{"GET", "/../webui.go", 404, ""},
		{"POST", "/", 405, ""},
	} {
		w := get(h, c.method, c.path)
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.body) {
			t.Errorf("%s %s = %d %q", c.method, c.path, w.Code, w.Body)
		}
		if got := w.Header().Get("Content-Security-Policy"); !strings.Contains(got, "default-src 'none'") {
			t.Errorf("%s %s: policy %q", c.method, c.path, got)
		}
	}
	if got := get(h, "GET", "/assets/a-1.js").Header().Get("Cache-Control"); !strings.Contains(got, "immutable") {
		t.Errorf("asset Cache-Control %q", got)
	}
}

func TestSaysWhenTheClientIsNotBuilt(t *testing.T) {
	w := get(handler(fstest.MapFS{".gitkeep": {}}), "GET", "/")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "npm run build") {
		t.Errorf("%d %q", w.Code, w.Body)
	}
}

// Without a manifest an iPhone cannot add the page to its home screen, which is
// what web push needs there.
func TestTheManifestMayBeRead(t *testing.T) {
	w := get(handler(fstest.MapFS{"index.html": {Data: []byte("x")}, "manifest.webmanifest": {Data: []byte("{}")}}), "GET", "/manifest.webmanifest")
	if got := w.Header().Get("Content-Security-Policy"); !strings.Contains(got, "manifest-src 'self'") {
		t.Errorf("policy %q", got)
	}
	if got := w.Header().Get("Content-Type"); got != "application/manifest+json" {
		t.Errorf("type %q", got)
	}
}
