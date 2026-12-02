// The channel label of e2e.js against the vectors internal/e2e is held to
// (internal/e2e/testdata/channel_vectors.json): a terminal derives what it
// always did, the control socket derives something else, and the two do not
// open each other's frames.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const window = {};
new Function("window", readFileSync(new URL("../src/e2e.js", import.meta.url), "utf8"))(window);
const E = window.FlockdeckE2E;
const v = JSON.parse(readFileSync(new URL("../../internal/e2e/testdata/channel_vectors.json", import.meta.url), "utf8"));

const bytes = (s) => new Uint8Array(Buffer.from(s, "base64url"));
const b64 = (b) => Buffer.from(b).toString("base64url");
const text = new TextEncoder();
const ALG = { name: "ECDH", namedCurve: "P-256" };

async function pair(name) {
  const pub = bytes(v[name + "Public"]);
  const jwk = { kty: "EC", crv: "P-256", d: v[name + "Private"], x: b64(pub.subarray(1, 33)), y: b64(pub.subarray(33, 65)) };
  return {
    priv: await crypto.subtle.importKey("jwk", jwk, ALG, false, ["deriveBits"]),
    pub: await crypto.subtle.importKey("raw", pub, ALG, true, []),
  };
}

async function sessions(channel) {
  const [ds, de, hs, he] = await Promise.all(["deviceStatic", "deviceEph", "hostStatic", "hostEph"].map(pair));
  return {
    device: await E.deriveSession(E.ROLE_DEVICE, ds.priv, ds.pub, de.priv, de.pub, hs.pub, he.pub, channel),
    host: await E.deriveSession(E.ROLE_HOST, hs.priv, hs.pub, he.priv, he.pub, ds.pub, de.pub, channel),
  };
}

for (const channel of ["terminal", "control"]) {
  test(`the ${channel} channel matches the shared vectors`, async () => {
    const { device, host } = await sessions(channel);
    assert.equal(b64(await device.seal(text.encode("from the device"))), v[channel + "DeviceFrame"]);
    assert.equal(b64(await host.seal(text.encode("from the host"))), v[channel + "HostFrame"]);
  });
}

test("a session with no channel named is a terminal's", async () => {
  const { device } = await sessions(undefined);
  assert.equal(b64(await device.seal(text.encode("from the device"))), v.terminalDeviceFrame);
});

test("one channel does not open the other's frames", async () => {
  const control = await sessions("control");
  const terminal = await sessions("terminal");
  await assert.rejects(control.host.open(bytes(v.terminalDeviceFrame)), /authenticate/);
  await assert.rejects(terminal.host.open(bytes(v.controlDeviceFrame)), /authenticate/);
  await assert.rejects(control.device.open(bytes(v.terminalHostFrame)), /authenticate/);
});

test("an unknown channel is refused", async () => {
  for (const bad of ["", "pty", null]) await assert.rejects(sessions(bad), /unknown channel/);
});

test("startControlHandshake derives the control channel", async () => {
  const gen = async () => {
    const p = await crypto.subtle.generateKey(ALG, true, ["deriveBits"]);
    return { privateKey: p.privateKey, publicKey: p.publicKey, publicKeyRaw: new Uint8Array(await crypto.subtle.exportKey("raw", p.publicKey)) };
  };
  const device = await gen();
  const host = await gen();
  const { handshake, hello } = await E.startControlHandshake(device, E.encodePublicKey(host.publicKeyRaw));
  const answer = await E.respondHostHandshake(host.privateKey, host.publicKey, device.publicKey, hello, E.CHANNEL_CONTROL);
  const session = await handshake.finish(answer.response);
  const plain = await answer.session.open(await session.seal(text.encode("hi")));
  assert.equal(new TextDecoder().decode(plain), "hi");
});
