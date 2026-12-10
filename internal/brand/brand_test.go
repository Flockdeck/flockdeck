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
