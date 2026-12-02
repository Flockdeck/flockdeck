package e2e

import (
	"bytes"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"os"
	"testing"
)

// testdata/channel_vectors.json is shared with ui/test/e2e-channel.test.mjs.
// Its terminal frames were made by this package before there was a channel
// label, so they show a terminal still derives what it did.
func channelVectors(t *testing.T) (map[string]string, map[string]*ecdh.PrivateKey) {
	t.Helper()
	data, err := os.ReadFile("testdata/channel_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	v := map[string]string{}
	if err := json.Unmarshal(data, &v); err != nil {
		t.Fatal(err)
	}
	keys := map[string]*ecdh.PrivateKey{}
	for _, name := range []string{"deviceStatic", "deviceEph", "hostStatic", "hostEph"} {
		raw, err := base64.RawURLEncoding.DecodeString(v[name+"Private"])
		if err != nil {
			t.Fatal(err)
		}
		if keys[name], err = ecdh.P256().NewPrivateKey(raw); err != nil {
			t.Fatal(err)
		}
	}
	return v, keys
}

func vectorSessions(t *testing.T, ch Channel, k map[string]*ecdh.PrivateKey) (device, host *Session) {
	t.Helper()
	device, err := newSession(ch, RoleDevice, k["deviceStatic"], k["deviceEph"], k["hostStatic"].PublicKey(), k["hostEph"].PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	host, err = newSession(ch, RoleHost, k["hostStatic"], k["hostEph"], k["deviceStatic"].PublicKey(), k["deviceEph"].PublicKey())
	if err != nil {
		t.Fatal(err)
	}
	return device, host
}

func TestChannelVectors(t *testing.T) {
	v, k := channelVectors(t)
	for _, ch := range []Channel{ChannelTerminal, ChannelControl} {
		device, host := vectorSessions(t, ch, k)
		for name, got := range map[string][]byte{
			string(ch) + "DeviceFrame": device.Seal([]byte("from the device")),
			string(ch) + "HostFrame":   host.Seal([]byte("from the host")),
		} {
			if enc := base64.RawURLEncoding.EncodeToString(got); enc != v[name] {
				t.Errorf("%s = %s, want %s", name, enc, v[name])
			}
		}
	}
}

func TestChannelsDoNotOpenEachOther(t *testing.T) {
	_, k := channelVectors(t)
	for _, pair := range [][2]Channel{{ChannelTerminal, ChannelControl}, {ChannelControl, ChannelTerminal}} {
		device, _ := vectorSessions(t, pair[0], k)
		_, host := vectorSessions(t, pair[1], k)
		if _, err := host.Open(device.Seal([]byte("x"))); err == nil {
			t.Errorf("a %s host opened a %s frame", pair[1], pair[0])
		}
		otherDevice, _ := vectorSessions(t, pair[1], k)
		_, sameHost := vectorSessions(t, pair[0], k)
		if _, err := otherDevice.Open(sameHost.Seal([]byte("x"))); err == nil {
			t.Errorf("a %s device opened a %s frame", pair[1], pair[0])
		}
	}
}

// The public handshake functions without a channel are the terminal's, and a
// handshake whose ends name different channels does not agree.
func TestChannelHandshakes(t *testing.T) {
	_, k := channelVectors(t)
	dev, host := k["deviceStatic"], k["hostStatic"]
	try := func(d, h Channel) bool {
		dh, hello, err := StartDeviceHandshakeOn(d, dev, host.PublicKey())
		if err != nil {
			t.Fatal(err)
		}
		hs, resp, err := RespondHostHandshakeOn(h, host, dev.PublicKey(), hello)
		if err != nil {
			t.Fatal(err)
		}
		ds, err := dh.Finish(resp)
		if err != nil {
			t.Fatal(err)
		}
		got, err := hs.Open(ds.Seal([]byte("x")))
		return err == nil && bytes.Equal(got, []byte("x"))
	}
	if !try(ChannelControl, ChannelControl) || !try(ChannelTerminal, ChannelTerminal) {
		t.Error("matching channels do not agree")
	}
	if try(ChannelControl, ChannelTerminal) || try(ChannelTerminal, ChannelControl) {
		t.Error("different channels agree")
	}

	dh, hello, err := StartDeviceHandshake(dev, host.PublicKey())
	if err != nil || dh.channel != ChannelTerminal {
		t.Fatalf("StartDeviceHandshake: channel %q, %v", dh.channel, err)
	}
	if _, _, err := RespondHostHandshakeOn("", host, dev.PublicKey(), hello); err == nil {
		t.Error("an empty channel was accepted")
	}
	if _, _, err := StartDeviceHandshakeOn("pty", dev, host.PublicKey()); err == nil {
		t.Error("an unknown channel was accepted")
	}
}
