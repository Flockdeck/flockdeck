// Package webui embeds the built client and serves it. The client is built from
// ide/web into dist and is not committed; without it a page says how to build
// it.
package webui

import (
	"bytes"
	"embed"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"
)

//go:embed all:dist
var embedded embed.FS

// csp allows nothing from anywhere but the host itself: no third-party script,
// style or font. Inline styles are allowed because CodeMirror and xterm.js
// create their style elements at run time.
const csp = "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; " +
	"img-src 'self' data: blob:; manifest-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

const notBuilt = `<!doctype html><meta charset="utf-8"><title>Flockdeck</title>
<p>The client is not part of this build. Run <code>npm ci && npm run build</code> in ide/web, then build Flockdeck again.</p>
`

// Handler serves the embedded client.
func Handler() http.Handler {
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // the directory is embedded above
	}
	return handler(dist)
}

func handler(dist fs.FS) http.Handler {
	files := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
			if _, err := fs.Stat(dist, name); err != nil {
				h.Set("Content-Type", "text/html; charset=utf-8")
				_, _ = io.WriteString(w, notBuilt)
				return
			}
		} else {
			// No directory listings, and nothing that only keeps the
			// directory in git.
			fi, err := fs.Stat(dist, name)
			if err != nil || fi.IsDir() || strings.HasPrefix(fi.Name(), ".") {
				http.NotFound(w, r)
				return
			}
			if strings.HasPrefix(name, "assets/") {
				h.Set("Cache-Control", "public, max-age=31536000, immutable") // names carry a content hash
			}
		}
		if strings.HasSuffix(r.URL.Path, ".webmanifest") {
			h.Set("Content-Type", "application/manifest+json") // not every system knows it
		}
		// The build writes name.gz beside each file that compresses well.
		packed, err := fs.ReadFile(dist, name+".gz")
		if err != nil {
			files.ServeHTTP(w, r)
			return
		}
		h.Set("Vary", "Accept-Encoding")
		if !acceptsGzip(r.Header.Get("Accept-Encoding")) {
			files.ServeHTTP(w, r)
			return
		}
		h.Set("Content-Encoding", "gzip")
		// The type is taken from name, and the length from the packed bytes.
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(packed))
	})
}

// acceptsGzip reports whether an Accept-Encoding header takes gzip, by name
// or as *. A weight of zero refuses it.
func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		coding, params, _ := strings.Cut(part, ";")
		coding = strings.ToLower(strings.TrimSpace(coding))
		if coding != "gzip" && coding != "x-gzip" && coding != "*" {
			continue
		}
		q, ok := strings.CutPrefix(strings.ReplaceAll(params, " ", ""), "q=")
		return !ok || strings.Trim(q, "0.") != ""
	}
	return false
}
