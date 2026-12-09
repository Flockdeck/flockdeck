package tunnel

import (
	"encoding/json"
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

// readLegacy returns the previous app's settings, or false when there is
// nothing usable: no directory, no file, an empty or damaged one, or no token.
// The file is only read. A read that fails while the old app is saving is tried
// again briefly.
func readLegacy(dir string) (oldRemote, bool) {
	var b []byte
	var err error
	for i := 0; i < 4; i++ {
		if b, err = os.ReadFile(filepath.Join(dir, remoteFile)); err == nil || os.IsNotExist(err) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	var old oldRemote
	if err != nil || json.Unmarshal(b, &old) != nil {
		return oldRemote{}, false
	}
	old.Token = strings.TrimSpace(old.Token)
	return old, old.Token != ""
}

// importLegacy carries the previous app's relay account into the settings and
// saves them. It runs only when this program has no remote.json of its own, so
// it never replaces a newer account, and it never touches the old file. Any
// failure leaves things as they were, and the person signs up as usual.
func (r *Remote) importLegacy() bool {
	if r.cfg.LegacyDir == "" {
		return false
	}
	old, ok := readLegacy(r.cfg.LegacyDir)
	if !ok {
		return false
	}
	relay := strings.TrimSuffix(strings.TrimSpace(old.Relay), "/")
	if relay == "" || strings.EqualFold(relay, oldDefaultRelay) {
		relay = DefaultRelay
	}
	if _, err := apiBase(relay); err != nil {
		return false
	}
	// New refuses to start without keys and never makes them.
	if _, err := secure.EnsureHostIdentity(r.cfg.StateDir); err != nil {
		return false
	}
	set := settings{Enabled: old.Enabled == nil || *old.Enabled, Relay: relay, Credential: old.Token, Imported: true}
	if err := r.save(set); err != nil {
		return false
	}
	if r.cfg.Log != nil {
		// What was carried over, never the credential.
		r.cfg.Log.Printf("tunnel: kept the remote access account from the previous version (relay %s)", relay)
	}
	return true
}
