package files

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// linkDir makes link lead to target: a junction on Windows, which needs no
// privilege, and a symlink elsewhere.
func linkDir(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
			t.Skipf("mklink: %v %s", err, out)
		}
		return
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func TestTheStateDirectoryIsRefused(t *testing.T) {
	root := t.TempDir() // a project rooted above it
	state := filepath.Join(root, "config", "flockdeck-ide")
	if err := os.MkdirAll(filepath.Join(state, "identity"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		filepath.Join(state, "host.json"):             "needle token",
		filepath.Join(state, "identity", "seed"):      "needle key",
		filepath.Join(root, "config", "ordinary.txt"): "needle fine",
	} {
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	linkDir(t, state, filepath.Join(root, "link"))
	Protect(state)
	defer Protect(filepath.Join(root, "nothing"))

	paths := []string{"config/flockdeck-ide/host.json", "config/flockdeck-ide/identity/seed", "link/host.json"}
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		paths = append(paths, "CONFIG/Flockdeck-IDE/host.json")
	}
	for _, p := range paths {
		if data, _, err := Read(root, p); err == nil {
			t.Errorf("read %s: %s", p, data)
		}
		if err := Write(root, p+".new", "", []byte("x")); err == nil {
			t.Error("wrote beside", p)
		}
		if err := Delete(root, p); err == nil {
			t.Error("deleted", p)
		}
		if err := Rename(root, p, "taken"); err == nil {
			t.Error("moved", p)
		}
	}
	if _, err := Tree(root, "config/flockdeck-ide"); err == nil {
		t.Error("listed it")
	}
	tree, err := Tree(root, "config")
	if err != nil || len(tree.Entries) != 1 || tree.Entries[0].Name != "ordinary.txt" {
		t.Error(tree.Entries, err)
	}
	// Nor can a folder that holds it be taken away.
	if err := Delete(root, "config"); err == nil {
		t.Error("deleted the folder above")
	}
	if err := Rename(root, "config", "elsewhere"); err == nil {
		t.Error("moved the folder above")
	}
	if err := Create(root, "config/flockdeck-ide/new", proto.KindFile); err == nil {
		t.Error("created a file in it")
	}
	names, err := Names(context.Background(), root)
	if err != nil || strings.Contains(strings.Join(names.Paths, " "), "host.json") || strings.Contains(strings.Join(names.Paths, " "), "seed") {
		t.Error(names.Paths, err)
	}
	var hits bytes.Buffer
	if err := Search(context.Background(), root, "needle", false, &hits); err != nil {
		t.Fatal(err)
	}
	if s := hits.String(); !strings.Contains(s, "ordinary.txt") || strings.Contains(s, "token") || strings.Contains(s, "key") {
		t.Error(s)
	}
	if got, ok := snapshot(root, "config"); !ok || len(got) != 1 {
		t.Error("the watcher sees", got)
	}
	if _, ok := snapshot(root, "config/flockdeck-ide"); ok {
		t.Error("the watcher looks inside")
	}
	if _, err := (&Projects{}).Open(filepath.Join(state, "identity")); err == nil {
		t.Error("opened as a project")
	}
	if data, _, err := Read(root, "config/ordinary.txt"); err != nil || string(data) != "needle fine" {
		t.Error(err)
	}
}

// files.read asks for a file's size before it reads it. That answer must not
// tell a watching device which names exist in the state directory.
func TestSizeRefusesTheStateDirectory(t *testing.T) {
	root := t.TempDir()
	state := filepath.Join(root, "state")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "host.json"), []byte("token"), 0o600); err != nil {
		t.Fatal(err)
	}
	Protect(state)
	defer Protect(filepath.Join(root, "nothing"))
	for _, p := range []string{"state/host.json", "state/missing.json"} {
		_, err := Size(root, p)
		wantCode(t, err, proto.CodeForbidden)
	}
}
