package webui

import (
	"bytes"
	"compress/gzip"
	"io"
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
}

// A built file's name carries a hash of its content, so a browser keeps it for
// good. The page and everything else are read fresh, so a new build shows on
// the next load.
func TestCachesOnlyHashedAssets(t *testing.T) {
	h := handler(fstest.MapFS{
		"index.html":           {Data: []byte("<p>client</p>")},
		"assets/a-1.js":        {Data: []byte("1")},
		"manifest.webmanifest": {Data: []byte("{}")},
		"sw.js":                {Data: []byte("2")},
	})
	for path, want := range map[string]string{
		"/assets/a-1.js":        "public, max-age=31536000, immutable",
		"/":                     "no-store",
		"/manifest.webmanifest": "no-store",
		"/sw.js":                "no-store",
		"/missing.js":           "no-store",
	} {
		if got := get(h, "GET", path).Header().Get("Cache-Control"); got != want {
			t.Errorf("%s: Cache-Control %q, want %q", path, got, want)
		}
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

func gzipped(t *testing.T, s string) []byte {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if _, err := io.WriteString(z, s); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// The build writes name.gz beside a file; a browser that takes gzip gets that,
// one that does not gets the file, and caches keep the two apart.
func TestSendsTheGzippedCopyToABrowserThatTakesIt(t *testing.T) {
	script := "let client = 1;"
	h := handler(fstest.MapFS{
		"index.html":       {Data: []byte("<p>client</p>")},
		"index.html.gz":    {Data: gzipped(t, "<p>client</p>")},
		"assets/a-1.js":    {Data: []byte(script)},
		"assets/a-1.js.gz": {Data: gzipped(t, script)},
		"assets/f-1.woff2": {Data: []byte("font")},
	})
	for _, c := range []struct {
		path, accept, encoding, vary, body, contentType string
	}{
		{"/assets/a-1.js", "gzip, deflate, br", "gzip", "Accept-Encoding", script, "javascript"},
		{"/assets/a-1.js", "GZIP;q=0.5", "gzip", "Accept-Encoding", script, "javascript"},
		{"/assets/a-1.js", "*", "gzip", "Accept-Encoding", script, "javascript"},
		{"/assets/a-1.js", "", "", "Accept-Encoding", script, "javascript"},
		{"/assets/a-1.js", "br", "", "Accept-Encoding", script, "javascript"},
		{"/assets/a-1.js", "gzip;q=0", "", "Accept-Encoding", script, "javascript"},
		{"/assets/a-1.js", "gzip; q=0.0", "", "Accept-Encoding", script, "javascript"},
		{"/", "gzip", "gzip", "Accept-Encoding", "<p>client</p>", "text/html"},
		// Nothing to choose between, so nothing varies.
		{"/assets/f-1.woff2", "gzip", "", "", "font", ""},
	} {
		r := httptest.NewRequest("GET", c.path, nil)
		if c.accept != "" {
			r.Header.Set("Accept-Encoding", c.accept)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		got := w.Header()
		body := w.Body.String()
		if got.Get("Content-Encoding") == "gzip" {
			z, err := gzip.NewReader(w.Body)
			if err != nil {
				t.Fatalf("%s (%q): %v", c.path, c.accept, err)
			}
			b, _ := io.ReadAll(z)
			body = string(b)
		}
		if w.Code != 200 || got.Get("Content-Encoding") != c.encoding || got.Get("Vary") != c.vary || body != c.body {
			t.Errorf("%s (%q): %d, encoding %q, vary %q, body %q", c.path, c.accept, w.Code, got.Get("Content-Encoding"), got.Get("Vary"), body)
		}
		if !strings.Contains(got.Get("Content-Type"), c.contentType) {
			t.Errorf("%s (%q): type %q", c.path, c.accept, got.Get("Content-Type"))
		}
		if !strings.Contains(got.Get("Content-Security-Policy"), "script-src 'self'") {
			t.Errorf("%s (%q): policy %q", c.path, c.accept, got.Get("Content-Security-Policy"))
		}
	}
}

// Text from agents, repositories and other people is drawn as text, never as
// markup; should some ever get through as a script, the policy still stops
// it: scripts come from the client's own files alone (only the embedded
// client is served, so no file an agent writes is one), never inline, from
// eval, a data: or blob: address, or another site, and the page cannot be
// framed, given another base or posted from.
func TestThePolicyStopsAnInjectedScript(t *testing.T) {
	directives := map[string]string{}
	for _, d := range strings.Split(csp, ";") {
		name, value, _ := strings.Cut(strings.TrimSpace(d), " ")
		directives[name] = value
	}
	for name, want := range map[string]string{
		"default-src":     "'none'",
		"script-src":      "'self'",
		"base-uri":        "'none'",
		"form-action":     "'none'",
		"frame-ancestors": "'none'",
	} {
		if got := directives[name]; got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	for _, name := range []string{"script-src-elem", "script-src-attr", "worker-src", "object-src", "frame-src", "child-src"} {
		if v, ok := directives[name]; ok && v != "'none'" && v != "'self'" {
			t.Errorf("%s widens the policy: %q", name, v)
		}
	}
	if strings.Contains(csp, "unsafe-eval") || strings.Contains(csp, "strict-dynamic") {
		t.Errorf("the policy allows eval: %s", csp)
	}
}
