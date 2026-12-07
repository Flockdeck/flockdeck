//go:build !js

// Not for js: go test cannot read a seed corpus there on Windows.
package secure

import (
	"bytes"
	"testing"

	"github.com/jmwri/flockdeck/ide/proto"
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
