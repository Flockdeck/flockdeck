package tunnel

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/coder/websocket"

	"github.com/jmwri/flockdeck/ide/internal/secure"
)

// FuzzControl feeds messages of the relay's control connection. A message
// is read or refused, never more: a tunnel id it gives is one the host may
// dial, and a stated key is the key the message named, whole.
func FuzzControl(f *testing.F) {
	key := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{7}, secure.FingerprintSize))
	f.Add([]byte(`{"type":"open","tunnel":"t-1_A"}`))
	f.Add([]byte(`{"type":"open","tunnel":"t1","emailPair":{"fingerprint":"` + key + `"}}`))
	f.Add([]byte(`{"type":"open","tunnel":"../x","emailPair":{}}`))
	f.Add([]byte(`{"type":"closed","tunnel":"t1","routeId":"r","pair":true}`))
	f.Add([]byte(`{"type":"open","tunnel":"t1","emailPair":null}`))
	f.Add([]byte(`[]`))
	f.Fuzz(func(t *testing.T, data []byte) {
		c, err := readControl(websocket.MessageText, data)
		if err != nil {
			return
		}
		if c.Tunnel != "" && !validTunnelID(c.Tunnel) {
			t.Fatalf("gave the tunnel %q", c.Tunnel)
		}
		if c.Stated != nil {
			if !c.EmailPair {
				t.Fatal("a stated key without a pairing by email")
			}
			var named struct {
				EmailPair struct {
					Fingerprint string `json:"fingerprint"`
				} `json:"emailPair"`
			}
			if json.Unmarshal(data, &named) != nil || named.EmailPair.Fingerprint != base64.RawURLEncoding.EncodeToString(c.Stated[:]) {
				t.Fatalf("stated a key the message did not name: %x", c.Stated[:])
			}
		}
		if _, err := readControl(websocket.MessageBinary, data); err == nil {
			t.Fatal("read a binary message")
		}
	})
}
