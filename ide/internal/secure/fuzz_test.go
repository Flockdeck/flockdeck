//go:build !js

// Not for js: go test cannot read a seed corpus there on Windows.
package secure

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
	"github.com/jmwri/flockdeck/ide/proto/wire"
)

func FuzzReadRecord(f *testing.F) {
	rec, _ := encodeRecord([]byte(`{"sig":"AA"}`), maxSetup)
	f.Add(rec)
	f.Add([]byte{0, 0, 0, 1})
	f.Fuzz(func(t *testing.T, b []byte) {
		msg, err := readRecord(bytes.NewReader(b), maxAPI)
		if err != nil {
			return
		}
		again, err := encodeRecord(msg, maxAPI)
		if err != nil || !bytes.Equal(again, b[:len(again)]) {
			t.Fatal("an accepted record does not encode back", err)
		}
		proto.Decode(msg)
		var m bindingMsg
		readJSON(bytes.NewReader(b), &m)
	})
}

func FuzzFrame(f *testing.F) {
	f.Add([]byte{1, 0, 0, 0, 0, '{', '}'})
	f.Fuzz(func(t *testing.T, b []byte) {
		fr, err := proto.Decode(b)
		if err != nil {
			return
		}
		if again, err := fr.Encode(); err != nil || !bytes.Equal(again, b) {
			t.Fatal("an accepted frame does not encode back", err)
		}
	})
}

// FuzzBinding feeds the JSON of the peer's binding record, the first thing
// either side reads after TLS, as a pairing and a paired connection read it.
func FuzzBinding(f *testing.F) {
	key := make([]byte, 32)
	k := b64.EncodeToString(key)
	for _, m := range []bindingMsg{{Sig: "AA"}, {Sig: "AA", Ed25519: &k}} {
		b, _ := json.Marshal(m)
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, content []byte) {
		b, err := encodeRecord(content, maxSetup)
		if err != nil {
			return
		}
		for _, pairing := range []bool{true, false} {
			if _, err := readBinding(bytes.NewReader(b), pairing, key, []byte("message")); err == nil {
				t.Fatal("a binding signed by nobody was accepted")
			}
		}
	})
}

// FuzzStatus feeds the JSON of the host's status record, which says what a
// device may do.
func FuzzStatus(f *testing.F) {
	for _, st := range []statusMsg{{Status: statusReady, Role: "owner"}, {Status: statusPending}} {
		b, _ := json.Marshal(st)
		f.Add(b)
	}
	f.Fuzz(func(t *testing.T, content []byte) {
		b, err := encodeRecord(content, maxSetup)
		if err != nil {
			return
		}
		var st statusMsg
		if readJSON(bytes.NewReader(b), &st) != nil {
			return
		}
		if role, err := st.role(); err == nil && !role.Allows(wire.RoleWatch) {
			t.Fatalf("status %q granted %q", st.Status, role)
		}
	})
}
