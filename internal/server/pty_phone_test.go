package server

import (
	"context"
	"crypto/ecdh"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/jmwri/flockdeck/internal/e2e"
	"github.com/jmwri/flockdeck/internal/remote"
)

// phoneRig is what a phone needs to be one that may type: a key of its own on
// the roster, marked verified, and the host key to handshake against.
type phoneRig struct {
	host    *ecdh.PrivateKey
	devices map[string]*ecdh.PrivateKey
}

// verifiedPhones gives srv remote access, enrolled as given if at all, under which each of
// devices is paired with a verified key.
func verifiedPhones(t *testing.T, srv *Server, enrolledAs *remote.Status, devices ...string) *phoneRig {
	t.Helper()
	host, err := e2e.GenerateStaticKey()
	if err != nil {
		t.Fatal(err)
	}
	rig := &phoneRig{host: host, devices: map[string]*ecdh.PrivateKey{}}
	fake := &approvalsFake{
		e2eFakeRemote: e2eFakeRemote{
			capable:   map[string]bool{},
			hostPriv:  host,
			devicePub: map[string]*ecdh.PublicKey{},
		},
		keys:   map[string][]byte{},
		states: map[string]remote.VerifyState{},
	}
	for _, d := range devices {
		priv, err := e2e.GenerateStaticKey()
		if err != nil {
			t.Fatal(err)
		}
		rig.devices[d] = priv
		fake.capable[d] = true
		fake.devicePub[d] = priv.PublicKey()
		fake.keys[d] = priv.PublicKey().Bytes()
		fake.setState(d, fake.keys[d], remote.Verified)
	}
	if enrolledAs != nil {
		fake.ok, fake.st = true, *enrolledAs
	}
	srv.SetRemote(fake)
	return rig
}

// dial opens a pane's terminal as device does, handshake and all.
func (rig *phoneRig) dial(t *testing.T, ts *httptest.Server, paneID, device string) (*websocket.Conn, *e2e.Session) {
	t.Helper()
	conn := dialRemotePTYDevice(t, ts, paneID, device)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dh, hello, err := e2e.StartDeviceHandshake(rig.devices[device], rig.host.PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Write(ctx, websocket.MessageBinary, hello); err != nil {
		t.Fatalf("send the handshake hello: %v", err)
	}
	_, response, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read the handshake response: %v", err)
	}
	sess, err := dh.Finish(response)
	if err != nil {
		t.Fatal(err)
	}
	return conn, sess
}
