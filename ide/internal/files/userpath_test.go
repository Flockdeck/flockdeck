package files

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

func TestUserPath(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"relative":      "relative",
		`  "relative" `: "relative",
		`"`:             `"`,
	}
	if runtime.GOOS == "windows" {
		cases[`C:/Users/x/proj`] = `C:\Users\x\proj`
		cases[`c:\Users\x\proj\`] = `C:\Users\x\proj`
		cases[`"C:\Users\x\my proj"`] = `C:\Users\x\my proj`
		cases[`/c/Users/x/proj`] = `C:\Users\x\proj`
		cases[`/d`] = `D:\`
		cases[`/d/`] = `D:\`
		cases[`/cd/x`] = `\cd\x`
		cases[`//server/share/x`] = `\\server\share\x`
	} else {
		cases[`/home/x/proj/`] = `/home/x/proj`
		cases[`/c/x`] = `/c/x`
	}
	if home, err := os.UserHomeDir(); err == nil {
		cases["~"] = filepath.Clean(home)
		cases["~/code/app"] = filepath.Join(home, "code", "app")
		cases[`"~/code"`] = filepath.Join(home, "code")
		cases["~other/x"] = filepath.Clean("~other/x")
	}
	for in, want := range cases {
		if got := userPath(in); got != want {
			t.Errorf("userPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// Every way of writing one folder opens the same project.
func TestOpenAcceptsEveryWayOfWritingAFolder(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	p, err := OpenProjects(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, err := p.Open(filepath.ToSlash(root))
	if err != nil {
		t.Fatal(err)
	}
	ways := []string{root, `"` + root + `"`, " " + root + " "}
	if runtime.GOOS == "windows" {
		lower := strings.ToLower(root[:1]) + root[1:]
		ways = append(ways, lower, "/"+strings.ToLower(root[:1])+filepath.ToSlash(root[2:]))
		if first.Root != strings.ToUpper(root[:1])+root[1:] {
			t.Errorf("stored root %q", first.Root)
		}
	}
	for _, w := range ways {
		x, err := p.Open(w)
		if err != nil || x.ID != first.ID {
			t.Errorf("Open(%q) = %+v, %v", w, x, err)
		}
		dir, err := p.Checkout(proto.CheckoutParams{ProjectID: x.ID, Checkout: w})
		if err != nil || dir != first.Root {
			t.Errorf("Checkout(%q) = %q, %v", w, dir, err)
		}
	}
	if l := p.List(); len(l) != 1 {
		t.Errorf("listed %d projects", len(l))
	}
}
