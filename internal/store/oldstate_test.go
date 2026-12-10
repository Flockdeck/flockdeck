package store

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A layout under the pre-normalisation hash is not read and a save of the
// same root leaves it where it is.
func TestAPreNormalisationLayoutIsLeftAloneBySave(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		t.Skip("the two names only differ where case is folded")
	}
	isolateConfig(t)
	root := `/Users/Jim/Repo`
	if runtime.GOOS == "windows" {
		root = `C:\Users\Jim\Repo`
	}
	dir, _ := Dir()
	old := filepath.Join(dir, "layout-"+hashString(filepath.Clean(root))+".json")
	body := fmt.Sprintf(`{"version":2,"root":%q,"tabs":[{"title":"old"}]}`, root)
	if err := os.WriteFile(old, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if st, err := Load(root); err != nil || st != nil {
		t.Fatalf("Load = %v, %v; the old name should not be read", st, err)
	}
	if err := Save(root, &State{}); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(old); err != nil || !strings.Contains(string(got), `"old"`) {
		t.Errorf("the old-name layout changed: %q, %v", got, err)
	}
}
