package repoguard

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jmwri/flockdeck/internal/sysproc"
)

// maxTracked is the largest file the repository may hold outside allowed.
const maxTracked = 2 << 20

// allowed are the tracked files that may be built programs or larger than
// maxTracked, each with why. None is today: the largest tracked file is a
// 170 KB document, and fonts and images are well under the limit.
var allowed = map[string]string{}

// No built program and nothing over maxTracked is committed: a helper's
// 19.7 MB test build nearly was. Only each file's first bytes are read.
func TestNoProgramOrLargeFileIsTracked(t *testing.T) {
	root := moduleRoot(t)
	cmd := exec.Command("git", "ls-files", "-z")
	cmd.Dir = root
	sysproc.NoWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		t.Skipf("git ls-files: %v", err)
	}
	for _, name := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if name == "" || allowed[name] != "" {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(name))
		fi, err := os.Lstat(path)
		if err != nil || !fi.Mode().IsRegular() {
			continue // deleted in the work tree, a link or a submodule
		}
		if fi.Size() > maxTracked {
			t.Errorf("%s is %.1f MB; the most a tracked file may be is %d MB", name, float64(fi.Size())/(1<<20), maxTracked>>20)
		}
		if kind := programKind(path); kind != "" {
			t.Errorf("%s is a built %s program; build into a folder git ignores, outside the repository", name, kind)
		}
	}
}

// programKind is the kind of built program the file at path is, from its
// header, or "" for anything else.
func programKind(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	head := make([]byte, 64)
	n, _ := io.ReadFull(f, head)
	return kindOf(head[:n], f)
}

// kindOf reads head, a file's first bytes, and for a PE header the signature
// it points to through at.
func kindOf(head []byte, at io.ReaderAt) string {
	switch {
	case bytes.HasPrefix(head, []byte("\x7fELF")):
		return "ELF"
	case len(head) >= 4 && machO[binary.BigEndian.Uint32(head)]:
		return "Mach-O"
	case bytes.HasPrefix(head, []byte("MZ")) && len(head) >= 0x40:
		// The DOS header points at "PE\0\0"; a text that starts with MZ does not.
		sig := make([]byte, 4)
		if _, err := at.ReadAt(sig, int64(binary.LittleEndian.Uint32(head[0x3c:]))); err == nil && string(sig) == "PE\x00\x00" {
			return "Windows (PE)"
		}
	}
	return ""
}

// machO are the Mach-O magic numbers as the first four bytes read big-endian:
// 32 and 64 bit, either byte order, and a universal binary.
var machO = map[uint32]bool{0xfeedface: true, 0xfeedfacf: true, 0xcefaedfe: true, 0xcffaedfe: true, 0xcafebabe: true}

// moduleRoot finds the directory holding go.mod, above the one the test runs in.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test's directory")
		}
		dir = parent
	}
}
