package tunnel

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jmwri/flockdeck/ide/internal/secure"
)

// The previous app (v0.9.x) kept its remote account in remote.json in its own
// state directory. Its host token is the same kind of credential the IDE's
// channel takes, so a person who updates keeps the account, and with it the
// plan and the subscription, by carrying that token over once.

// oldDefaultRelay is the address a machine enrolled early on may still hold.
// The relay answers on it, and the IDE's default is the one that replaced it.
const oldDefaultRelay = "https://relay.flockdeck.ai"

// oldRemote is the part of the previous app's remote.json that is read.
type oldRemote struct {
	Relay   string `json:"relay"`
	Token   string `json:"token"`
	Enabled *bool  `json:"enabled"` // absent means enabled
}

// readLegacy returns the previous app's settings. They have no token when there
// is nothing to import: no directory, no file or no token. The file is only
// read. A read that fails while the old app is saving is tried again briefly.
func readLegacy(dir string) (oldRemote, error) {
	var b []byte
	var err error
	for i := 0; i < 4; i++ {
		if b, err = os.ReadFile(filepath.Join(dir, remoteFile)); err == nil || os.IsNotExist(err) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if os.IsNotExist(err) {
		return oldRemote{}, nil
	}
	if err != nil {
		return oldRemote{}, err
	}
	var old oldRemote
	if err := json.Unmarshal(b, &old); err != nil {
		// Not the decoder's own text, which can quote the file.
		return oldRemote{}, errDamaged
	}
	old.Token = strings.TrimSpace(old.Token)
	return old, nil
}

var errDamaged = errors.New("its settings file is damaged")

// importLegacy carries the previous app's relay account into the settings and
// saves them. It runs only when this program has no remote.json of its own, so
// it never replaces a newer account, and it never touches the old file.
//
// A failure is logged and kept in importErr, which Status shows. Nothing is
// written, so the next start and the next Enable try again. A damaged old file
// is only logged: there is no account in it to wait for.
func (r *Remote) importLegacy() {
	err := r.tryImport()
	if err != nil && r.cfg.Log != nil {
		r.cfg.Log.Printf("tunnel: could not keep the remote access account from the previous version: %v", err)
	}
	if errors.Is(err, errDamaged) {
		err = nil
	}
	if err != nil {
		err = fmt.Errorf("The remote access account from the previous version could not be kept: %w. "+
			"Turn remote access on to try again, or give a relay address or join code to start without it.", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.importErr = err
}

func (r *Remote) tryImport() error {
	if r.cfg.LegacyDir == "" {
		return nil
	}
	old, err := readLegacy(r.cfg.LegacyDir)
	if err != nil || old.Token == "" {
		return err
	}
	relay := strings.TrimSuffix(strings.TrimSpace(old.Relay), "/")
	if relay == "" || strings.EqualFold(relay, oldDefaultRelay) {
		relay = DefaultRelay
	}
	if _, err := apiBase(relay); err != nil {
		return fmt.Errorf("its relay address cannot be used: %w", err)
	}
	// New refuses to start without keys and never makes them.
	if _, err := secure.EnsureHostIdentity(r.cfg.StateDir); err != nil {
		return err
	}
	set := settings{Enabled: old.Enabled == nil || *old.Enabled, Relay: relay, Credential: old.Token, Imported: true}
	if err := r.save(set); err != nil {
		return err
	}
	if r.cfg.Log != nil {
		// What was carried over, never the credential.
		r.cfg.Log.Printf("tunnel: kept the remote access account from the previous version (relay %s)", relay)
	}
	return nil
}
