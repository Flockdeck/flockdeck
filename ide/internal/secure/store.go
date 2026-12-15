//go:build !js

package secure

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	identityDir = "identity"
	mldsaFile   = "mldsa.seed"
	edFile      = "ed25519.seed"
)

// LoadHostIdentity reads identity/ under the state directory. It is
// fs.ErrNotExist only when there is no identity directory at all; keys that
// are there and cannot be read are an error, and must stop remote access.
func LoadHostIdentity(stateDir string) (*Identity, error) {
	dir := filepath.Join(stateDir, identityDir)
	if _, err := os.Lstat(dir); err != nil {
		return nil, err
	}
	read := func(name string) ([]byte, error) {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			// Not wrapped: a missing file here must not read as "no identity".
			return nil, fmt.Errorf("secure: host key %s: %v", name, err)
		}
		if len(b) != SeedSize {
			return nil, fmt.Errorf("secure: host key %s is damaged: %d bytes", name, len(b))
		}
		return b, nil
	}
	ms, err := read(mldsaFile)
	if err != nil {
		return nil, err
	}
	es, err := read(edFile)
	if err != nil {
		return nil, err
	}
	signer, err := NewSigner(es)
	if err != nil {
		return nil, err
	}
	return NewIdentity(ms, signer)
}

// EnsureHostIdentity loads the host's identity, making one first if there is
// none. It never replaces one.
func EnsureHostIdentity(stateDir string) (*Identity, error) {
	id, err := LoadHostIdentity(stateDir)
	if !errors.Is(err, fs.ErrNotExist) {
		return id, err
	}
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		return nil, err
	}
	// Made whole beside its place and renamed in, so that a crash leaves no
	// half of an identity.
	tmp, err := os.MkdirTemp(stateDir, identityDir+".tmp-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	if err := private(tmp); err != nil {
		return nil, fmt.Errorf("secure: protecting the machine's keys: %w", err)
	}
	for _, name := range []string{mldsaFile, edFile} {
		if err := writeSynced(filepath.Join(tmp, name), NewSeed()); err != nil {
			return nil, err
		}
	}
	if err := os.Rename(tmp, filepath.Join(stateDir, identityDir)); err != nil {
		// Someone else may have made it first.
		if id, lerr := LoadHostIdentity(stateDir); lerr == nil {
			return id, nil
		}
		return nil, err
	}
	return LoadHostIdentity(stateDir)
}

func writeSynced(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}
