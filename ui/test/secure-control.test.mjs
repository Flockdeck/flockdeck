// The move of a remote window onto /ws/control-e2e, against a fake host that
// runs the real handshake and sealing of e2e.js.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createControlUpgrade, controlE2EUrl, held, CHALLENGED, CHALLENGES_MAX, CHALLENGE_MS, NO_CHALLENGE_WORDS, PLAIN_NEVER, SETUP_MS, DESK_ACTS } from "../src/lib/securecontrol.js";
import { KEPT_AT_MACHINE } from "../src/lib/store.js";
import { createStore } from "../src/lib/store.js";
import { secureWords } from "../src/shell/SecureNote.js";
import { FakeClock, hello as helloMsg } from "./fakes.mjs";
import { loadE2E, waitFor, sleep } from "./termfakes.mjs";

const E = loadE2E();
const enc = new TextEncoder();
const dec = new TextDecoder();
// No relay to register with here.
globalThis.fetch = async () => ({ ok: true });

class Sock {
  static all = [];
  constructor(url) { this.url = url; this.readyState = 0; this.sent = []; this.closed = false; Sock.all.push(this); }
  send(d) { this.sent.push(d); }
  close() { if (this.closed) return; this.closed = true; this.readyState = 3; this.onclose?.({}); }
  open() { this.readyState = 1; this.onopen?.({}); }
  raw(data) { this.onmessage?.({ data }); }
  frame(o) { this.raw(JSON.stringify(o)); }
  drop(code, reason) { this.closed = true; this.readyState = 3; this.onclose?.({ code, reason }); }
  cmds() { return this.sent.filter((s) => typeof s === "string").map((s) => JSON.parse(s)); }
}
const plains = () => Sock.all.filter((s) => s.url === "ws-plain");
const sealeds = () => Sock.all.filter((s) => s.url === "ws-sealed");

const remoteHello = (key, over = {}) => helloMsg({ remote: true, e2ePublicKey: key, api: { major: 2, minor: 0, caps: ["controlE2E"] }, ...over });

let scopes = 0;
function make(scope = "/s" + ++scopes + "/") {
  Sock.all = [];
  const clock = new FakeClock();
  const timers = { setTimeout: clock.setTimeout, clearTimeout: clock.clearTimeout };
  const upgrade = createControlUpgrade({ url: "ws-sealed", scope, loadE2E: async () => E, WebSocket: Sock, ...timers });
  const store = createStore({ url: "ws-plain", WebSocket: Sock, upgrade, now: () => clock.now, ...timers });
  store.start();
  plains()[0].open();
  return { store, clock, scope };
}

// A desktop that answers on the control channel.
async function hostSide() {
  const pair = await crypto.subtle.generateKey({ name: "ECDH", namedCurve: "P-256" }, true, ["deriveBits"]);
  const pub = E.encodePublicKey(new Uint8Array(await crypto.subtle.exportKey("raw", pair.publicKey)));
  return {
    pub,
    answer: async (hello) => E.respondHostHandshake(pair.privateKey, pair.publicKey, (await E.getIdentity()).publicKey, hello, E.CHANNEL_CONTROL),
  };
}

// handshake plays the host up to the window's clientHello.
async function handshake(host) {
  await waitFor(() => sealeds().length > 0, "the encrypted socket");
  const sock = sealeds().at(-1);
  assert.equal(sock.binaryType, "arraybuffer");
  sock.open();
  assert.equal(sock.sent.length, 1);
  assert.equal(sock.sent[0].length, 65);
  const { session, response } = await host.answer(sock.sent[0]);
  sock.raw(response.slice().buffer);
  await waitFor(() => sock.sent.length > 1, "the clientHello");
  let read = 1;
  const next = async () => {
    await waitFor(() => sock.sent.length > read, "a sealed frame");
    const plain = await session.open(sock.sent[read++]);
    assert.equal(plain[0], 1);
    return JSON.parse(dec.decode(plain.subarray(1)));
  };
  const say = async (msg) => {
    const json = enc.encode(JSON.stringify(msg));
    const plain = new Uint8Array(json.length + 1);
    plain[0] = 1;
    plain.set(json, 1);
    const frame = await session.seal(plain);
    sock.raw(frame.slice().buffer);
    return frame;
  };
  const first = await next();
  assert.equal(first.type, "clientHello");
  assert.equal(first.client, "web");
  assert.ok(first.api);
  return { sock, next, say };
}

test("the window moves to the encrypted socket and closes the plain one at its hello", async () => {
  const host = await hostSide();
  const { store, scope } = make();
  const plain = plains()[0];
  plain.frame(remoteHello(host.pub));
  const h = await handshake(host);
  assert.equal(plain.closed, false, "closed before the sealed hello");
  await h.say(remoteHello(host.pub));
  await waitFor(() => store.getState().secure?.state === "on", "the move");
  assert.equal(plain.closed, true);
  assert.equal(store.getState().connection, "open");
  assert.equal(store.getState().hello.e2ePublicKey, host.pub);
  assert.equal(await E.getHostPin(scope), host.pub);
  assert.equal((await h.next()).type, "clientHello"); // the store's own, for the new hello

  // Sends and receives are in order, and privileged commands go sealed.
  store.send({ cmd: "changes", n: 1 });
  store.send({ cmd: "changes", n: 2 });
  assert.deepEqual([(await h.next()).n, (await h.next()).n], [1, 2]);
  await h.say({ type: "state", n: 1 });
  await h.say({ type: "state", n: 2 });
  await waitFor(() => store.getState().state?.n === 2, "the states");
  assert.equal(plain.cmds().some((c) => PLAIN_NEVER.includes(c.cmd)), false);
  store.stop();
  assert.equal(h.sock.closed, true);
});

test("a refusal says unverified with this window's own code, and nothing privileged goes plain", async () => {
  const host = await hostSide();
  const { store, clock, scope } = make();
  const plain = plains()[0];
  plain.frame(remoteHello(host.pub));
  await waitFor(() => sealeds().length === 1);
  sealeds()[0].open();
  sealeds()[0].drop(1008, "not allowed");
  await waitFor(() => store.getState().secure?.state === "unverified", "the refusal");
  const identity = await E.getIdentity();
  assert.equal(store.getState().secure.code, await E.fingerprint(identity.publicKeyRaw, E.decodePublicKeyRaw(host.pub)));
  assert.equal(await E.getHostPin(scope), null, "pinned a key that was never proved");
  for (const cmd of PLAIN_NEVER) assert.equal(store.send({ cmd }), false, cmd);
  assert.equal(plain.cmds().some((c) => PLAIN_NEVER.includes(c.cmd)), false);
  assert.equal(plain.closed, false);
  assert.ok(secureWords(store.getState().secure));
  // Tried again, so that verifying on the machine is picked up.
  clock.advance(2000);
  await waitFor(() => sealeds().length === 2, "the retry");
  store.stop();
  assert.equal(sealeds()[1].closed, true);
});

test("another key than the pinned one is not connected to, and not retried", async () => {
  const host = await hostSide();
  const other = await hostSide();
  const { store, clock, scope } = make();
  await E.pinHostKey(scope, other.pub);
  await sleep(10);
  plains()[0].frame(remoteHello(host.pub));
  await waitFor(() => store.getState().secure?.state === "mismatch", "the mismatch");
  assert.ok(store.getState().secure.code);
  clock.advance(120000);
  await sleep(20);
  assert.equal(sealeds().length, 0);
  assert.equal(store.send({ cmd: "commit" }), false);
  store.stop();
});

for (const [name, bad] of [
  ["a plaintext frame", async (h) => h.sock.raw(JSON.stringify({ type: "state" }))],
  ["a replayed frame", async (h) => { const f = await h.say({ type: "state" }); h.sock.raw(f.slice().buffer); }],
]) {
  test(name + " ends the encrypted connection and starts again from the plain one", async () => {
    const host = await hostSide();
    const { store, clock } = make();
    plains()[0].frame(remoteHello(host.pub));
    const h = await handshake(host);
    await h.say(remoteHello(host.pub));
    await waitFor(() => store.getState().secure?.state === "on");
    await bad(h);
    await waitFor(() => h.sock.closed, "the close");
    assert.equal(store.getState().connection, "waiting");
    assert.equal(store.send({ cmd: "startAgent" }), false);
    clock.advance(1000);
    assert.equal(plains().length, 2);
    store.stop();
  });
}

test("no answer in time is a failure", async () => {
  const host = await hostSide();
  const { store, clock } = make();
  plains()[0].frame(remoteHello(host.pub));
  await waitFor(() => sealeds().length === 1);
  clock.advance(SETUP_MS);
  assert.equal(store.getState().secure.state, "failed");
  assert.equal(sealeds()[0].closed, true);
  store.stop();
});

test("without the cap, the key, a full role or a remote hello nothing is attempted", async () => {
  const host = await hostSide();
  for (const msg of [
    remoteHello(host.pub, { api: { caps: [] } }),
    remoteHello(""),
    remoteHello(host.pub, { role: "viewer" }),
    remoteHello(host.pub, { remote: false }),
  ]) {
    const { store } = make();
    plains()[0].frame(msg);
    await sleep(20);
    assert.equal(sealeds().length, 0);
    assert.equal(store.getState().secure, null);
    assert.equal(store.send({ cmd: "startAgent" }), msg.remote !== true);
    store.stop();
  }
});

test("the address is the page's own directory, and the list is the desktop's", () => {
  assert.equal(controlE2EUrl({ href: "https://d.example/x/index.html", pathname: "/x/index.html", protocol: "https:" }), "wss://d.example/x/ws/control-e2e");
  const go = readFileSync(new URL("../../internal/server/relayscrub.go", import.meta.url), "utf8");
  const block = go.slice(go.indexOf("var relayRefusedCommands")).split(/\r?\n\}/)[0];
  const names = [...block.matchAll(/^\s*"(\w+)":/gm)].map((m) => m[1]);
  const only = readFileSync(new URL("../../internal/server/encrypted_only.go", import.meta.url), "utf8");
  const table = only.slice(only.indexOf("var encryptedOnly")).split(/\r?\n\}/)[0];
  names.push(...[...table.matchAll(/^\s*"(\w+)":/gm)].map((m) => m[1]));
  assert.deepEqual([...PLAIN_NEVER].sort(), names.sort());
});

// moved is a window on the encrypted socket, with the clientHello of the new hello read.
async function moved() {
  const host = await hostSide();
  const made = make();
  plains()[0].frame(remoteHello(host.pub));
  const h = await handshake(host);
  await h.say(remoteHello(host.pub));
  await waitFor(() => made.store.getState().secure?.state === "on", "the move");
  await h.next();
  return { ...made, h };
}

test("each lifted command fetches its own challenge when asked for, and carries it", async () => {
  const { store, h } = await moved();
  assert.equal(held(store.getState()), false);
  let n = 0;
  // What stays at the machine the store does not send from a relay window.
  for (const cmd of CHALLENGED.filter((c) => !KEPT_AT_MACHINE.includes(c))) {
    assert.equal(store.send({ cmd, id: "x" }), true, cmd);
    const ask = await h.next();
    assert.equal(ask.cmd, "actChallenge", cmd);
    const challenge = "c" + ++n;
    await h.say({ type: "actChallenge", req: ask.req, challenge, expiresMs: 15000 });
    assert.deepEqual(await h.next(), { cmd, id: "x", challenge });
  }
  // A challenge nothing waits for sends nothing.
  await h.say({ type: "actChallenge", req: "act1", challenge: "again" });
  store.send({ cmd: "changes" });
  assert.equal((await h.next()).cmd, "changes");
  store.stop();
});

test("at most eight challenges are waited for, and a refusal or silence ends the wait", async () => {
  const { store, clock, h } = await moved();
  for (let i = 0; i < CHALLENGES_MAX; i++) assert.equal(store.send({ cmd: "gitPush", req: "p" + i }), true);
  assert.equal(store.send({ cmd: "gitPush" }), false);
  const asks = [];
  for (let i = 0; i < CHALLENGES_MAX; i++) asks.push(await h.next());
  await h.say({ type: "notice", text: "Too many", error: true, req: asks[0].req });
  await waitFor(() => store.getState().notice?.text === "Too many", "the refusal");
  assert.equal(store.getState().notice.req, "p0", "under the command's own req");
  assert.equal(store.send({ cmd: "gitPull" }), true);
  assert.equal((await h.next()).cmd, "actChallenge");
  clock.advance(CHALLENGE_MS);
  assert.equal(store.getState().notice.text, NO_CHALLENGE_WORDS);
  // A challenge that comes after the wait ended runs nothing.
  await h.say({ type: "actChallenge", req: asks[1].req, challenge: "late" });
  store.send({ cmd: "changes" });
  assert.equal((await h.next()).cmd, "changes");
  store.stop();
});

test("a remote window off the encrypted socket is held, a desk window is not", () => {
  assert.equal(held({ remote: true, secure: null }), true);
  assert.equal(held({ remote: true, secure: { state: "unverified" } }), true);
  assert.equal(held({ remote: true, secure: { state: "on" } }), false);
  assert.equal(held({ remote: false, secure: null }), false);
});

test("the lists of what is kept at the machine and what acts are the desktop's", () => {
  const go = readFileSync(new URL("../../internal/server/e2e_desk.go", import.meta.url), "utf8");
  const table = (name) => go.slice(go.indexOf("var " + name)).split(/\r?\n\}/)[0];
  const kept = [...table("keptAtMachine").matchAll(/^\s*"(\w+)":/gm)].map((m) => m[1]);
  assert.deepEqual(KEPT_AT_MACHINE.filter((c) => kept.includes(c)).sort(), kept.sort());
  const acts = [...table("deskActs").split("{")[1].matchAll(/"(\w+)"/g)].map((m) => m[1]);
  assert.deepEqual([...DESK_ACTS].sort(), acts.sort());
});

test("on the encrypted socket the window is the desk but for what stays there", async () => {
  const { store, h } = await moved();
  assert.equal(store.getState().remote, false);
  assert.equal(store.getState().relay, true);
  assert.equal(store.watchTeam("r"), true);
  assert.equal((await h.next()).cmd, "teamWatch");
  for (const cmd of KEPT_AT_MACHINE) assert.equal(store.send({ cmd }), false, cmd);
  store.stop();
});

test("a watch asked on the plain socket is sent when the encrypted one says hello, and the window is held again when it goes", async () => {
  const host = await hostSide();
  const { store } = make();
  plains()[0].frame(remoteHello(host.pub));
  assert.equal(store.getState().remote, true);
  assert.equal(store.watchTeam("r"), false);
  assert.equal(store.watchStructured("p"), false);
  assert.equal(plains()[0].cmds().some((c) => c.cmd === "teamWatch" || c.cmd === "structuredWatch"), false);
  const h = await handshake(host);
  await h.say(remoteHello(host.pub));
  await waitFor(() => store.getState().secure?.state === "on", "the move");
  const sent = [(await h.next()), (await h.next()), (await h.next())].map((c) => c.cmd || c.type);
  assert.deepEqual(sent.sort(), ["clientHello", "structuredWatch", "teamWatch"]);
  h.sock.drop(1006, "gone");
  await waitFor(() => store.getState().remote === true, "held again");
  assert.equal(store.send({ cmd: "paneSend" }), false);
  store.stop();
});
