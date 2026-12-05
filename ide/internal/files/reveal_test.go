package files

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestRevealIsForThisComputerAndStaysInTheProject(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "a b,c.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	projects, err := OpenProjects(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project, err := projects.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	var shown []string
	atDesk := true
	call := reveal(projects, func(context.Context) bool { return atDesk }, func(p string, _ bool) error {
		shown = append(shown, filepath.Base(p))
		return nil
	})
	ask := func(path string) error {
		_, err := call(context.Background(), nil, proto.PathParams{CheckoutParams: proto.CheckoutParams{ProjectID: project.ID}, Path: path})
		return err
	}
	if err := ask("a b,c.txt"); err != nil || len(shown) != 1 || shown[0] != "a b,c.txt" {
		t.Fatal(shown, err)
	}
	for _, bad := range []string{"../x", "/etc", "missing.txt"} {
		if ask(bad) == nil {
			t.Errorf("showed %q", bad)
		}
	}
	atDesk = false
	if ask("a b,c.txt") == nil || len(shown) != 1 {
		t.Fatal("a remote caller opened a folder", shown)
	}
}
