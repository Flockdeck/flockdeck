package brand

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The sites' icons are the application's own, copied because an embed
// cannot reach ide/web, so the copies must stay the same pictures. Line
// endings are set aside for the SVG: a checkout may hold it with CRLF.
func TestTheIconsAreTheAppsIcons(t *testing.T) {
	public := filepath.Join("..", "..", "ide", "web", "public")
	for _, c := range []struct {
		ours, app string
		text      bool
	}{
		{"favicon.svg", "icon.svg", true},
		{"apple-touch-icon.png", "icon-180.png", false},
	} {
		ours, err := File(c.ours)
		if err != nil {
			t.Fatal(err)
		}
		app, err := os.ReadFile(filepath.Join(public, c.app))
		if err != nil {
			t.Fatal(err)
		}
		if c.text {
			ours, app = bytes.ReplaceAll(ours, []byte("\r"), nil), bytes.ReplaceAll(app, []byte("\r"), nil)
		}
		if !bytes.Equal(ours, app) {
			t.Errorf("internal/brand/%s differs from ide/web/public/%s; copy the app's icon over it", c.ours, c.app)
		}
	}
}

// The tokens go where the sheet's one marker line is, and a sheet with none,
// or two, is refused rather than written without its colours.
func TestWithTokensFillsTheOneMarker(t *testing.T) {
	got, err := WithTokens([]byte("a {}\n/* tokens */\nb {}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(got, []byte("a {}\n/* The design's tokens")) || !bytes.Contains(got, []byte(":root {")) || !bytes.HasSuffix(got, []byte("}\nb {}\n")) {
		t.Errorf("WithTokens gave:\n%s", got)
	}
	for _, css := range []string{"a {}\n", "/* tokens */\n/* tokens */\n"} {
		if _, err := WithTokens([]byte(css)); err == nil {
			t.Errorf("%q was taken", css)
		}
	}
}
