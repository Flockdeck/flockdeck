package lsp

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
)

// A file outside the project is read only once a server has pointed to it,
// and only when it is text.
func TestExternalReadsOnlyFilesAServerPointedTo(t *testing.T) {
	m := New(Options{})
	defer m.Close()
	dir := t.TempDir()
	src := filepath.Join(dir, "fmt.go")
	if err := os.WriteFile(src, []byte("package fmt\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "a.bin")
	if err := os.WriteFile(bin, []byte{0xff, 0xfe, 0}, 0o600); err != nil {
		t.Fatal(err)
	}
	code := func(err error) proto.Code {
		var pe *proto.Error
		if errors.As(err, &pe) {
			return pe.Code
		}
		return ""
	}

	if _, err := m.External(proto.LSPExternalParams{Path: src}); code(err) != proto.CodeForbidden {
		t.Fatalf("a file no server named: %v", err)
	}
	m.pointed.add(src)
	m.pointed.add(bin)
	got, err := m.External(proto.LSPExternalParams{Path: src})
	if err != nil || got.Text != "package fmt\n" {
		t.Fatalf("got %q, %v", got.Text, err)
	}
	if _, err := m.External(proto.LSPExternalParams{Path: bin}); code(err) != proto.CodeInvalid {
		t.Fatalf("a file that is not text: %v", err)
	}
	if _, err := m.External(proto.LSPExternalParams{Path: "fmt.go"}); code(err) != proto.CodeForbidden {
		t.Fatalf("a relative path: %v", err)
	}
	if _, err := m.External(proto.LSPExternalParams{Path: dir}); code(err) != proto.CodeForbidden {
		t.Fatalf("a folder no server named: %v", err)
	}
}
