package trust

import (
	"bytes"
	"context"
	"crypto/rand"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/jmwri/flockdeck/ide/internal/secure"
	"github.com/jmwri/flockdeck/ide/proto"
)

// scripted is a pairing Channel that reads its messages in turn, then ends.
type scripted struct {
	mu    sync.Mutex
	msgs  [][]byte
	peer  secure.PublicKeys
	wrote int
}

func (c *scripted) Peer() secure.PublicKeys { return c.peer }

func (c *scripted) Read(context.Context) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.msgs) == 0 {
		return nil, io.EOF
	}
	b := c.msgs[0]
	c.msgs = c.msgs[1:]
	return b, nil
}

func (c *scripted) Write(context.Context, []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wrote++
	return nil
}

func (c *scripted) Close() error { return nil }

// secretMark in a fuzzed message is replaced by the open link's secret, so
// that what follows a right secret is reached too.
const secretMark = "@SECRET@"

// FuzzPairing feeds a pairing connection's messages, one per line, as a
// device that holds a link, or guesses at one, sends them. The host must end
// the connection once its input does, and whatever it stores is one device,
// waiting to be verified, that may only watch, with a clean name.
func FuzzPairing(f *testing.F) {
	ok := `{"pair":{"secret":"` + secretMark + `","name":"Phone"}}`
	f.Add([]byte(ok))
	f.Add([]byte(ok + "\n" + `{"abort":"mismatch"}`))
	f.Add([]byte(`{"pair":{"secret":"` + secretMark + `","name":"Key","passkey":{"id":"AAAA","publicKey":"AAAA","alg":-7}}}`))
	f.Add([]byte(`{"pair":{"secret":"wrong","name":"x"}}`))
	f.Add([]byte(`{"abort":"mismatch"}`))
	f.Add([]byte(`{"pair":{"secret":"` + secretMark + `","name":"‮evil\u0000` + strings.Repeat("n", 100) + `"}}{"pair":null}`))
	f.Add([]byte(`{"pair":{"secret":"` + secretMark + `","name":"a","role":"owner"}}`))
	f.Add([]byte(`{"listed":"abc"}`))
	signer, err := secure.NewSigner(secure.NewSeed())
	if err != nil {
		f.Fatal(err)
	}
	machine, err := secure.NewIdentity(secure.NewSeed(), signer)
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, input []byte) {
		s := Open(Options{Dir: t.TempDir(), Machine: "build-01", Relay: &fakeRelay{}, SecretTimeout: time.Second})
		defer s.Close()
		l, err := s.StartPairing(context.Background(), "https://app.example", machine.Fingerprint(), Shell)
		if err != nil {
			t.Fatal(err)
		}
		input = bytes.ReplaceAll(input, []byte(secretMark), []byte(secretOf(l)))
		peer := secure.PublicKeys{MLDSA: make([]byte, 64), Ed25519: make([]byte, 32)}
		_, _ = rand.Read(peer.MLDSA)
		_, _ = rand.Read(peer.Ed25519)
		c := &scripted{msgs: bytes.Split(input, []byte("\n")), peer: peer}
		served := make(chan struct{})
		go func() { defer close(served); s.ServePairing(context.Background(), c) }()
		select {
		case <-served:
		case <-time.After(10 * time.Second):
			t.Fatal("the pairing did not end with its input")
		}
		list, err := s.List()
		if err != nil {
			t.Fatal(err)
		}
		if len(list) > 1 {
			t.Fatalf("one connection stored %d devices", len(list))
		}
		for _, d := range list {
			if d.Role != proto.RoleWatch || !d.Pending || d.VerifiedAt != "" {
				t.Fatalf("stored %+v", d)
			}
			if d.Name == "" || !utf8.ValidString(d.Name) || utf8.RuneCountInString(d.Name) > maxName || d.Name != CleanName(d.Name) {
				t.Fatalf("stored the name %q", d.Name)
			}
		}
	})
}
