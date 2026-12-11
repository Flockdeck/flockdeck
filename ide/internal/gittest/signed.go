package gittest

import (
	"os"
	"path/filepath"
	"testing"
)

// SignedHead commits on top of dir's HEAD a commit that carries a signature,
// with the same tree, and sets log.showSignature and a gpg.program that writes
// to a marker file. It returns the commit's id and the marker's path: the
// marker exists once anything has shown the commit with its signature checked.
func SignedHead(t testing.TB, dir string) (id, marker string) {
	t.Helper()
	marker = filepath.ToSlash(filepath.Join(t.TempDir(), "ran"))
	program := filepath.Join(t.TempDir(), "gpg.sh")
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho ran >> '"+marker+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	head := Run(t, dir, "rev-parse", "HEAD")
	signed := "tree " + Run(t, dir, "rev-parse", "HEAD^{tree}") + "\n" +
		"parent " + head + "\n" +
		"author A <a@example.com> 1700000000 +0000\n" +
		"committer A <a@example.com> 1700000000 +0000\n" +
		"gpgsig -----BEGIN PGP SIGNATURE-----\n \n abc\n -----END PGP SIGNATURE-----\n\nsigned\n"
	object := filepath.Join(t.TempDir(), "commit")
	if err := os.WriteFile(object, []byte(signed), 0o600); err != nil {
		t.Fatal(err)
	}
	id = Run(t, dir, "hash-object", "-t", "commit", "-w", object)
	Run(t, dir, "update-ref", "-m", "move", "HEAD", id)
	Run(t, dir, "config", "log.showSignature", "true")
	Run(t, dir, "config", "gpg.program", filepath.ToSlash(program))
	return id, marker
}
