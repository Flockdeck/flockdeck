import { test } from "node:test";
import assert from "node:assert/strict";
import { createClient, type Connect, type SocketHandlers } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import type { ConnectionState, Transport } from "../src/net/transport.ts";
import { machineBackoff, remoteConnect, troubleOf, type Remote, type Trouble } from "../src/net/remote/connect.ts";
import { RelayError, relayAsk, relayTunnels, type Tunnel } from "../src/net/remote/relay.ts";
import type { Bytes, Channel, Keys, Secure } from "../src/net/remote/secure.ts";
import { fromBase64url, toBase64url } from "../src/net/remote/text.ts";
import { cleanName } from "../src/net/remote/name.ts";
import { browserPersistence, createVault, hostId, type KeyValue, type Machine, type Persistence } from "../src/net/remote/vault.ts";
import { parseEmailFragment, parseFragment, parseLink, takeFragment } from "../src/pair/link.ts";
import { askForLink, emailLinkGone, emailRelayText, linkSentText, openEmailLink, type EmailPairing, type EmailState } from "../src/pair/emailpair.ts";
import { emailPairedText } from "../src/pair/RemoteRoot.tsx";
import { enrolPasskey } from "../src/pair/passkey.ts";
import { linkFailed, resumePairing, startPairing, type Pairing, type PairState } from "../src/pair/pairing.ts";
import { readFileSync } from "node:fs";
import { cascade, dismiss, inDesktopWindow, lapsedText, lostText, noticeText, refusedLongText, unseen, who } from "../src/devices/model.ts";

function memoryKeyValue(): KeyValue & { data: Map<string, unknown> } {
  const data = new Map<string, unknown>();
  return {
    data,
    get: async (s, k) => data.get(s + "/" + k),
    all: async (s) => [...data].filter(([k]) => k.startsWith(s + "/")).map(([, v]) => v),
    put: async (s, k, v) => void data.set(s + "/" + k, v),
    async add(s, k, v) {
      if (!data.has(s + "/" + k)) data.set(s + "/" + k, v);
      return data.get(s + "/" + k);
    },
    delete: async (s, k) => void data.delete(s + "/" + k),
  };
}

const enc = (v: unknown) => new TextEncoder().encode(JSON.stringify(v));
const dec = (b: Uint8Array) => JSON.parse(new TextDecoder().decode(b));
const fill = (n: number, v: number): Bytes => new Uint8Array(n).fill(v);
const print = fill(48, 7);
const linkText = `1.${toBase64url(fill(16, 1))}.${toBase64url(fill(16, 2))}.${toBase64url(print)}`;
const link = parseFragment(linkText)!;
const hostKeys: Keys = { mldsa: fill(8, 3), ed25519: fill(32, 4), fingerprint: print };

const codeError = (code: string) => Object.assign(new Error(code), { code });

/** A channel whose other end is the test. */
function fakeChannel() {
  const sent: Bytes[] = [];
  const queue: (Bytes | Error)[] = [];
  let waiting: (() => void) | undefined;
  let replace!: () => void;
  const push = (v: Bytes | Error) => {
    queue.push(v);
    waiting?.();
  };
  const channel: Channel & { closes: number; onWrite?: (b: Bytes) => void } = {
    role: "owner",
    host: hostKeys,
    closes: 0,
    async read() {
      while (queue.length === 0) await new Promise<void>((r) => (waiting = r));
      const v = queue.shift()!;
      if (v instanceof Error) throw v;
      return v;
    },
    async write(b) {
      sent.push(b);
      channel.onWrite?.(b);
    },
    close() {
      channel.closes++;
      push(codeError("aborted"));
    },
    replace: new Promise<void>((r) => (replace = r)),
    closed: new Promise<void>(() => {}),
  };
  return { channel, sent, push, say: (v: unknown) => push(enc(v)), askReplace: () => replace() };
}

const tunnel: Tunnel = { send() {}, close() {}, listen() {} };

function fakeRemote(
  dial: () => Promise<Channel>,
  dialPair: () => Promise<Channel>,
  ask: (first: object) => Promise<Record<string, unknown>> = async () => ({}),
) {
  const db = memoryKeyValue();
  const opened: [string, object][] = [];
  let seeds = 0;
  const dialing = (channel: Promise<Channel>) => ({ push() {}, end() {}, abort() {}, channel });
  const secure: Secure = {
    newSeed: () => fill(32, 100 + seeds++),
    publicKeys: (_, ed) => ({ mldsa: fill(8, 9), ed25519: ed, fingerprint: fill(48, 9) }),
    fingerprint: () => print,
    grantMessage: () => fill(1, 0),
    signGrant: () => fill(1, 0),
    safetyCode: () => ["11111", "22222", "33333", "44444", "55555", "66666", "77777", "88888"],
    backoff: () => ({ delay: () => 5, ended() {} }),
    dial: () => dialing(dial()),
    dialPair: () => dialing(dialPair()),
    dialEmailPair: () => dialing(dialPair()),
  };
  const remote: Remote = {
    secure,
    vault: createVault(db),
    tunnels: async (path, first) => {
      opened.push([path, first]);
      return tunnel;
    },
    ask,
  };
  return { remote, db, opened };
}

const reach = <S extends PairState["step"]>(p: Pairing, step: S) =>
  new Promise<Extract<PairState, { step: S }>>((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error(`never reached ${step}, at ${p.state.step}`)), 2000);
    const check = (s: PairState) => {
      if (s.step !== step) return;
      clearTimeout(timer);
      resolve(s as Extract<PairState, { step: S }>);
    };
    p.watch(check);
    check(p.state);
  });

const pendingReply = { pending: { routeId: "r1", routeToken: "tok-secret", machine: "build‮-01\u0007", expiresAt: "2999-01-01T00:00:00Z" } };

function pairingRig(dial: () => Promise<Channel> = async () => Promise.reject(codeError("pending"))) {
  const ch = fakeChannel();
  const rig = fakeRemote(dial, async () => ch.channel);
  ch.channel.onWrite = (b) => {
    if (dec(b).pair) ch.say(pendingReply);
  };
  return { ...rig, ch };
}

test("a link is read from the fragment, which leaves the address", () => {
  assert.equal(parseLink(`https://app.example/pair#${linkText} `)?.secret, link.secret);
  assert.equal(parseFragment("#1.a.b.c"), undefined);
  assert.equal(parseFragment(linkText.replace("1.", "2.")), undefined);
  assert.equal(parseLink("https://app.example/pair"), undefined);
  const replaced: string[] = [];
  const at = { hash: "#" + linkText, pathname: "/pair", search: "" };
  assert.equal(takeFragment(at, { replaceState: (_, __, url) => void replaced.push(url) }), "#" + linkText);
  assert.deepEqual(replaced, ["/pair"]);
});

test("hostile names are cleaned and base64url is strict", () => {
  assert.equal(cleanName("a‮b c\n​d"), "ab cd");
  assert.equal(cleanName("x".repeat(99)).length, 64);
  assert.equal(cleanName("‮"), "unnamed machine");
  assert.equal(cleanName(7), "unnamed machine");
  assert.equal(fromBase64url("AB=="), undefined);
  assert.equal(fromBase64url("AB"), undefined); // spare bits set
  assert.deepEqual([...fromBase64url("AA")!], [0]);
});

test("cleanName removes what Go's CleanName removes", () => {
  // Private use, unassigned, replacement, variation selectors, default ignorables.
  for (const c of ["\u{e000}", "\u{378}", "�", "️", "\u{e0100}", "͏", "ㅤ", "ᅟ"]) {
    assert.equal(cleanName(`a${c}b`), "ab", c.codePointAt(0)!.toString(16));
  }
  assert.equal(cleanName("Zoë's 笔记本 #2 😀"), "Zoë's 笔记本 #2 😀");
});

test("pairing keeps nothing readable and finishes only when matched and verified", async () => {
  const rig = pairingRig();
  const p = startPairing(rig.remote, link, "Work laptop", { passkey: async () => ({ id: "i", publicKey: "k" }) });
  const code = await reach(p, "code");
  assert.equal(code.machine, "build-01");
  assert.equal(code.sameName, false);
  assert.deepEqual(rig.opened, [["pair", { rendezvous: link.rendezvous }]]);
  assert.deepEqual(dec(rig.ch.sent[0]!), { pair: { secret: link.secret, name: "Work laptop", passkey: { id: "i", publicKey: "k" } } });

  rig.ch.say({ verified: { role: "watch" } });
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(p.state.step, "code", "verified alone is not enough");
  assert.equal((await rig.remote.vault.machines()).length, 0);
  await p.matches();
  await reach(p, "done");
  const quiet = startPairing(pairingRig().remote, link, "Work laptop");
  try {
    const before = await reach(quiet, "code");
    await quiet.matches();
    assert.deepEqual((await reach(quiet, "waiting")).code, before.code, "the code stays up while the machine checks it");
  } finally {
    quiet.stop();
  }

  const [m] = await rig.remote.vault.machines();
  assert.equal(m!.id, hostId(print));
  assert.equal((await rig.remote.vault.pending()).length, 0);
  assert.equal(m!.edPrivate.extractable, false);
  assert.equal(((await rig.db.get("keys", "aes")) as CryptoKey).extractable, false);
  assert.ok(!new TextDecoder().decode(m!.token.data).includes("tok-secret"));
  assert.equal(new TextDecoder().decode(await rig.remote.vault.open(m!.token)), "tok-secret");
});

test("a link never replaces a pin before it is verified, and a same name is warned about", async () => {
  const rig = pairingRig();
  const pin = (id: string): Machine => ({
    id, name: "build-01", deviceName: "old", edPrivate: undefined as unknown as CryptoKey, edPublic: fill(32, 0),
    seed: { iv: fill(12, 0), data: fill(1, 0) }, token: { iv: fill(12, 0), data: fill(1, 0) }, host: hostKeys, routeId: "old",
  });
  await rig.db.put("machines", hostId(print), pin(hostId(print)));
  await rig.db.put("machines", "other", pin("other"));
  const p = startPairing(rig.remote, link, "Work laptop");
  assert.equal((await reach(p, "code")).sameName, true);
  assert.equal((await rig.remote.vault.machine(hostId(print)))!.routeId, "old");
  p.stop();
});

test("a host that is not the link's is told nothing", async () => {
  const rig = fakeRemote(async () => Promise.reject(codeError("refused")), async () => Promise.reject(codeError("host_key")));
  const p = startPairing(rig.remote, link, "x");
  await reach(p, "wrongHost");
});

test("a refusal inside the channel deletes the new keys, and names the desktop that refused", async () => {
  const rig = pairingRig();
  const p = startPairing(rig.remote, link, "x");
  await reach(p, "code");
  rig.ch.say({ refused: {} });
  const failed = await reach(p, "failed");
  assert.equal((await rig.remote.vault.pending()).length, 0);
  assert.match(failed.reason ?? linkFailed, /^build-01 did not accept this device\. .*new link/);
});

test("a pairing that cannot reach Flockdeck Remote, or meets a limit, says so, not that the link is dead", async () => {
  for (const [error, want] of [
    [new RelayError(1006), /^Could not reach Flockdeck Remote\. Check that this device is online/],
    [new RelayError(1001), /^Could not reach Flockdeck Remote\./],
    [new RelayError(4008), /^Too many tries\. Wait a few minutes/],
    [new RelayError(4003), lapsedText],
    // Used, expired, or made by a desktop that is not connected: the relay cannot tell them apart.
    [new RelayError(4004), linkFailed],
    // The desktop closed the pairing: a wrong or used secret.
    [codeError("closed"), linkFailed],
  ] as const) {
    const rig = fakeRemote(async () => Promise.reject(codeError("x")), async () => Promise.reject(error));
    const remote = error instanceof RelayError ? { ...rig.remote, tunnels: () => Promise.reject(error) } : rig.remote;
    const failed = await reach(startPairing(remote, link, "x"), "failed");
    const said = failed.reason ?? linkFailed;
    if (typeof want === "string") assert.equal(said, want, String(error));
    else assert.match(said, want, String(error));
  }
});

test("It does not match: removed by the host, or the user is told to revoke", async () => {
  for (const [answer, want] of [
    [{ refused: {} }, "mismatch"],
    [new Error("closed"), "mismatchAfterYes"],
  ] as const) {
    const rig = pairingRig();
    const p = startPairing(rig.remote, link, "x", { abortMs: 200 });
    await reach(p, "code");
    rig.ch.channel.onWrite = (b) => {
      if (dec(b).abort === "mismatch") rig.ch.push(answer instanceof Error ? answer : enc(answer));
    };
    await p.doesNotMatch();
    assert.equal(p.state.step, want);
    assert.equal((await rig.remote.vault.pending()).length, 0);
    assert.equal((await rig.remote.vault.machines()).length, 0);
  }
});

test("It does not match after verified shows the revoke instruction", async () => {
  const rig = pairingRig();
  const p = startPairing(rig.remote, link, "Work laptop");
  await reach(p, "code");
  rig.ch.say({ verified: { role: "watch" } });
  await new Promise((r) => setTimeout(r, 20));
  await p.doesNotMatch();
  const s = await reach(p, "mismatchAfterYes");
  assert.deepEqual([s.machine, s.deviceName], ["build-01", "Work laptop"]);
  assert.equal(rig.ch.sent.length, 1);
});

test("with the pairing connection gone the answer comes from flockdeck/1", async () => {
  let tries = 0;
  const rig = pairingRig(async () => {
    if (tries++ < 2) throw codeError("pending");
    return fakeChannel().channel;
  });
  const p = startPairing(rig.remote, link, "x", { pollMs: 5 });
  await reach(p, "code");
  await p.matches();
  rig.ch.push(new Error("dropped"));
  await reach(p, "done");
  assert.equal(tries, 3);
});

test("a reload takes the pairing up again", async () => {
  const rig = pairingRig();
  const first = startPairing(rig.remote, link, "x");
  const shown = await reach(first, "code");
  first.stop();
  const [m] = await rig.remote.vault.pending();
  // A second vault over the same storage, as a new page would have.
  const again = resumePairing({ ...rig.remote, vault: createVault(rig.db) }, m!, { pollMs: 60_000 });
  await reach(again, "code");
  await again.matches();
  assert.equal(again.state.step, "waiting");
  again.stop();
  // Matched before the reload: the code the machine asks for is still shown.
  const [matched] = await rig.remote.vault.pending();
  const later = resumePairing({ ...rig.remote, vault: createVault(rig.db) }, matched!, { pollMs: 60_000 });
  try {
    assert.deepEqual((await reach(later, "waiting")).code, shown.code);
  } finally {
    later.stop();
  }
});

/** A page whose visibility the test sets. */
function fakePage(visibilityState: "visible" | "hidden") {
  const shown = new Set<() => void>();
  const page = {
    addEventListener() {},
    removeEventListener() {},
    document: {
      visibilityState: visibilityState as string,
      addEventListener: (_: string, l: () => void) => void shown.add(l),
      removeEventListener: (_: string, l: () => void) => void shown.delete(l),
    },
  };
  const show = () => {
    page.document.visibilityState = "visible";
    shown.forEach((l) => l());
  };
  return { page, show };
}

/** A timer the test fires by hand, and the waits it was asked for. */
function fakeLater() {
  const waits: number[] = [];
  let next: (() => void) | undefined;
  const later = (run: () => void, ms: number) => {
    waits.push(ms);
    next = run;
    return () => void (next === run && (next = undefined));
  };
  const fire = () => {
    const run = next;
    next = undefined;
    run?.();
  };
  return { waits, later, fire };
}

// Waits by the clock, not by turns of the event loop: the vault decrypts with
// WebCrypto, which Node runs on its thread pool, so a busy machine can pass a
// thousand turns before one decryption ends.
const soon = async (ok: () => boolean, ms = 5000) => {
  for (const end = Date.now() + ms; !ok(); ) {
    if (Date.now() > end) throw new Error("never happened");
    await new Promise((r) => setImmediate(r));
  }
};

async function waitingPairing(remote: Remote, expiresAt = "2999-01-01T00:00:00Z"): Promise<Machine> {
  const m = { ...(await storedMachine(remote)), matched: true, expiresAt };
  await remote.vault.savePending(m);
  return m;
}

test("a hidden page does not poll for the answer, and polls at once when shown again", async (t) => {
  const rig = fakeRemote(async () => Promise.reject(codeError("pending")), async () => fakeChannel().channel);
  // A dial starts by opening the route token, before its first wait. The
  // seed is opened too, once, for the safety code the waiting screen shows.
  let dials = 0;
  let token: unknown;
  const vault = { ...rig.remote.vault, open: (b: Parameters<typeof rig.remote.vault.open>[0]) => (b === token && dials++, rig.remote.vault.open(b)) };
  const remote = { ...rig.remote, vault };
  const timers = fakeLater();
  const view = fakePage("hidden");
  const m = await waitingPairing(remote);
  token = m.token;
  const p = resumePairing(remote, m, { later: timers.later, page: view.page });
  t.after(() => p.stop());
  await reach(p, "waiting");
  timers.fire();
  assert.equal(dials, 0);
  view.show();
  assert.equal(dials, 1);
  // It goes on polling after that.
  await soon(() => timers.waits.length === 2);
});

test("an expired pairing is deleted once the machine answers, and kept while the relay cannot be reached", async (t) => {
  for (const [error, kept] of [
    [codeError("pending"), false],
    [new RelayError(4001), false],
    [new RelayError(4004), true],
  ] as const) {
    const rig = fakeRemote(async () => Promise.reject(error), async () => fakeChannel().channel);
    const timers = fakeLater();
    const m = await waitingPairing(rig.remote, "2026-12-01T00:00:00Z");
    const p = resumePairing(rig.remote, m, { later: timers.later, now: () => Date.parse("2026-12-02T00:00:00Z") });
    t.after(() => p.stop());
    await reach(p, "waiting");
    timers.fire();
    const failed = await reach(p, "failed");
    assert.equal((await rig.remote.vault.pending()).length, kept ? 1 : 0, String(error));
    // Kept, it is offered again on the first screen.
    const want = kept ? /^Could not reach build-01 before the pairing expired\. .*Continue pairing with build-01/ : /^The pairing expired before build-01 verified this device\. .*new link/;
    assert.match(failed.reason ?? linkFailed, want, String(error));
  }
});

test("while the relay cannot be reached the polls space out up to a minute, and close up once the machine answers", async (t) => {
  const answers = [...Array<Error>(6).fill(new RelayError(4004)), new RelayError(4008), codeError("pending")];
  let dials = 0;
  const rig = fakeRemote(async () => Promise.reject(answers[dials++]), async () => fakeChannel().channel);
  const timers = fakeLater();
  const p = resumePairing(rig.remote, await waitingPairing(rig.remote), { later: timers.later, page: fakePage("visible").page });
  t.after(() => p.stop());
  await reach(p, "waiting");
  for (let i = 1; i <= answers.length; i++) {
    timers.fire();
    // At least: one fire that scheduled two polls would fail the exact list below.
    await soon(() => timers.waits.length >= i + 1);
  }
  assert.deepEqual(timers.waits, [3000, 6000, 12000, 24000, 48000, 60000, 60000, 60000, 3000]);
});

test("a passkey needs the user check, and its absence is allowed", async () => {
  let asked: PublicKeyCredentialCreationOptions | undefined;
  const made = await enrolPasskey("x", {
    create: async (o) => {
      asked = o!.publicKey;
      return { rawId: new Uint8Array([1]).buffer, response: { getPublicKey: () => new Uint8Array([2]).buffer } } as unknown as Credential;
    },
  });
  assert.deepEqual(made, { id: "AQ", publicKey: "Ag" });
  assert.equal(asked!.authenticatorSelection!.userVerification, "required");
  assert.equal(asked!.rp.id, undefined);
  // ES256 first; RS256 for the Windows Hello authenticators that offer only it.
  assert.deepEqual(asked!.pubKeyCredParams.map((p) => p.alg), [-7, -257]);
  assert.equal(await enrolPasskey("x", { create: async () => Promise.reject(new Error("no")) }), undefined);
});

async function storedMachine(remote: Remote): Promise<Machine> {
  const identity = await remote.vault.newIdentity(remote.secure, "x");
  return { ...identity, id: "m", name: "build-01", host: hostKeys, routeId: "r1", token: await remote.vault.seal(new TextEncoder().encode("tok")) };
}

test("the connection sends the route first and stops for a changed host key", async () => {
  let calls = 0;
  const rig = fakeRemote(async () => {
    calls++;
    throw codeError("host_key");
  }, async () => fakeChannel().channel);
  const m = await storedMachine(rig.remote);
  const troubles: Trouble[] = [];
  const connect = remoteConnect(rig.remote, m, (t) => troubles.push(t));
  const attempt = () => new Promise<boolean>((resolve) => void connect({ open() {}, message() {}, close: resolve }));
  assert.equal(await attempt(), true);
  assert.equal(await attempt(), true);
  assert.equal(calls, 1);
  assert.deepEqual(troubles, ["host_key"]);
  assert.deepEqual(rig.opened[0], ["connect", { routeId: "r1", token: "tok" }]);
});

test("a relay or version failure deletes nothing", async () => {
  for (const [error, trouble] of [
    [new RelayError(4001), "refused"],
    [new RelayError(4003), "lapsed"],
    [new RelayError(4004), "unreachable"],
    [new RelayError(4008), "limit"],
    // The relay's socket never opened: the relay is down or this device offline.
    [new RelayError(1006, false), "relay"],
    [codeError("version"), "version"],
  ] as const) {
    const rig = fakeRemote(async () => Promise.reject(error), async () => fakeChannel().channel);
    const m = await storedMachine(rig.remote);
    await rig.db.put("machines", m.id, m);
    const got = await new Promise<Trouble>((resolve) => {
      let t: Trouble;
      remoteConnect(rig.remote, m, (x) => (t = x))({ open() {}, message() {}, close: () => resolve(t) });
    });
    assert.equal(got, trouble);
    assert.ok(await rig.remote.vault.machine(m.id));
  }
});

// A relay that has just restarted answers 4001 until the host sends its routes
// again, and so does a desktop until it signs in again, perhaps an hour later:
// a refusal is tried again for as long as the page is open.
test("a machine that keeps refusing this device is tried for as long as the page is open, and a later accept reconnects", async (t) => {
  t.mock.timers.enable({ apis: ["Date"], now: 0 });
  let answer: RelayError | undefined = new RelayError(4001);
  const ch = fakeChannel();
  const rig = fakeRemote(async () => (answer ? Promise.reject(answer) : ch.channel), async () => fakeChannel().channel);
  const m = await storedMachine(rig.remote);
  await rig.db.put("machines", m.id, m);
  const troubles: Trouble[] = [];
  const connect = remoteConnect(rig.remote, m, (x) => troubles.push(x));
  const attempt = () => new Promise<boolean | "open">((resolve) => void connect({ open: () => resolve("open"), message() {}, close: resolve }));
  assert.equal(await attempt(), false);
  t.mock.timers.tick(119_000);
  assert.equal(await attempt(), false);
  // Any other answer starts the two minutes again.
  answer = new RelayError(4004);
  assert.equal(await attempt(), false);
  answer = new RelayError(4001);
  t.mock.timers.tick(1_000);
  assert.equal(await attempt(), false);
  t.mock.timers.tick(120_000);
  assert.equal(await attempt(), false, "still tried after two minutes");
  t.mock.timers.tick(3_600_000);
  assert.equal(await attempt(), false, "still tried an hour later");
  assert.deepEqual(troubles, ["refused", "refused", "unreachable", "refused", "refused_long", "refused_long"]);
  answer = undefined;
  assert.equal(await attempt(), "open", "the desktop took it back");
  assert.equal(troubles.at(-1), undefined);
  assert.ok(await rig.remote.vault.machine(m.id), "nothing is deleted");
});

test("past two minutes of refusals a machine is tried every 30 seconds, and otherwise on the usual schedule", () => {
  let trouble: Trouble = "refused";
  const delays = machineBackoff({ delay: () => 5, ended() {} }, () => trouble);
  assert.equal(delays.delay(), 5);
  trouble = "refused_long";
  assert.equal(delays.delay(), 30_000);
  trouble = "unreachable";
  assert.equal(delays.delay(), 5);
});

test("the relay's ready comes before any bytes", async () => {
  const sent: unknown[] = [];
  const ws: any = { send: (v: unknown) => sent.push(v), close: () => ws.onclose({ code: 4004 }) };
  let url = "";
  const open = relayTunnels("wss://relay.example/", (u) => ((url = u), ws));
  const opening = open("pair", { rendezvous: "abc" });
  ws.onopen();
  assert.equal(url, "wss://relay.example/api/ide/v1/pair");
  assert.equal(sent[0], '{"rendezvous":"abc"}');
  ws.onmessage({ data: '{"type":"ready"}' });
  const t = await opening;
  ws.onmessage({ data: new Uint8Array([5]).buffer });
  const got: number[] = [];
  t.listen((b) => got.push(...b), () => {});
  assert.deepEqual(got, [5]);
  t.send(new Uint8Array(150_000));
  assert.deepEqual(sent.slice(1).map((b) => (b as Uint8Array).length), [65536, 65536, 18928]);

  const refused = open("connect", {});
  ws.onmessage({ data: "{}" });
  await assert.rejects(refused, (e: RelayError) => e.code === 4004);
});

test("a relay socket that never opens says the relay was not reached; one closed after it opened, that the machine was not", async () => {
  const ws: any = { send() {}, close() {} };
  const open = relayTunnels("wss://relay.example", () => ws);
  const down = open("connect", {});
  ws.onclose({ code: 1006 });
  await assert.rejects(down, (e: RelayError) => !e.reached && troubleOf(e) === "relay");
  const away = open("connect", {});
  ws.onopen();
  ws.onclose({ code: 1006 });
  await assert.rejects(away, (e: RelayError) => e.reached && troubleOf(e) === "unreachable");
});

// A relay that restarts closes its tunnels with 1001: the code reaches the
// tunnel's end, the connection says so, and the reconnect policy is told, so
// the phone tries again every second or so instead of backing off.
test("a tunnel the relay closes as it restarts reconnects quickly", async () => {
  const ws: any = { send() {}, close() {} };
  const opening = relayTunnels("wss://relay.example", () => ws)("connect", {});
  ws.onopen();
  ws.onmessage({ data: '{"type":"ready"}' });
  const t = await opening;
  ws.onclose({ code: 1001 });
  const codes: number[] = [];
  t.listen(() => {}, (code) => codes.push(code));
  assert.deepEqual(codes, [1001], "a close before listen is still told");

  for (const [code, want] of [
    [1001, true],
    [1006, false],
  ] as const) {
    const ch = fakeChannel();
    const rig = fakeRemote(async () => ch.channel, async () => ch.channel);
    let end: ((code: number) => void) | undefined;
    rig.remote.tunnels = async () => ({ send() {}, close() {}, listen: (_data, onEnd) => (end = onEnd) });
    const m = await storedMachine(rig.remote);
    const closed = new Promise<[boolean, boolean | undefined]>((resolve) => {
      remoteConnect(rig.remote, m, () => {})({ open: () => queueMicrotask(() => (end!(code), ch.push(codeError("eof")))), message() {}, close: (u, r) => resolve([u, r]) });
    });
    assert.deepEqual(await closed, [false, want], `closed with ${code}`);
  }

  let quick = 0;
  let sockets = 0;
  const connect: Connect = (handlers) => {
    sockets++;
    if (sockets === 1) queueMicrotask(() => handlers.close(false, true));
    return { send() {}, close() {} };
  };
  const client = createClient(connect, { backoff: { delay: () => 60_000, ended() {}, restarting: () => quick++ } });
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(quick, 1);
  client.close();
});

const until = (t: Transport, ok: (s: ConnectionState) => boolean) =>
  new Promise<void>((resolve) => {
    if (ok(t.state)) return resolve();
    const off = t.watchState((s) => ok(s) && (off(), resolve()));
  });

test("a replaced connection is drained, with no gap", async () => {
  const host = new FakeHost();
  host.addProject("orchard", "/o", {});
  const sockets: { handlers: SocketHandlers; closed: boolean; hold: boolean; held: Uint8Array<ArrayBuffer>[] }[] = [];
  const connect: Connect = (handlers) => {
    const s = { handlers, closed: false, hold: false, held: [] as Uint8Array<ArrayBuffer>[] };
    sockets.push(s);
    const inner = host.connect({ ...handlers, message: (b) => (s.hold ? void s.held.push(b) : handlers.message(b)) });
    return { send: (b) => inner.send(b), close: () => ((s.closed = true), inner.close()) };
  };
  const t = createClient(connect, { drainSeconds: 5 });
  await until(t, (s) => s.status === "connected");
  const first = t.state;
  const statuses: string[] = [];
  t.watchState((s) => statuses.push(s.status));

  sockets[0]!.hold = true;
  const asked = t.call("projects.list", {});
  await new Promise((r) => setTimeout(r, 10));
  sockets[0]!.handlers.replace!();
  await until(t, (s) => s !== first);
  assert.deepEqual(statuses, ["connected"]);
  assert.equal(sockets[0]!.closed, false, "kept while a reply is outstanding");

  sockets[0]!.held.forEach((b) => sockets[0]!.handlers.message(b));
  assert.equal((await asked).projects.length, 1);
  await new Promise((r) => setTimeout(r, 10));
  assert.equal(sockets[0]!.closed, true);
  assert.equal((await t.call("projects.list", {})).projects.length, 1);
  t.close();
});

test("revoking takes what the device added or verified", () => {
  const d = (id: string, addedBy: string, verifiedBy = "shell") => ({ id, addedBy, verifiedBy, name: id, role: "owner" as const, addedAt: "", safetyCode: [], fingerprint: "" });
  const all = [d("a", "shell"), d("b", "a"), d("c", "shell", "b"), d("e", "shell")];
  assert.deepEqual(cascade(all, "a").map((x) => x.id), ["b", "c"]);
  const kept = new Map<string, string>();
  const storage = { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v), removeItem: (k: string) => void kept.delete(k) };
  const notices = [{ id: "n1" }, { id: "n2" }] as unknown as Parameters<typeof unseen>[0];
  dismiss("n1", storage);
  assert.deepEqual(unseen(notices, storage).map((n) => n.id), ["n2"]);
});

test("an open window that the machine turns away, or a relay limit holds back, says so and not that sessions are running", () => {
  assert.equal(lostText("pc", "refused", 2), "pc isn't available right now. Reconnecting, attempt 2.");
  assert.equal(lostText("pc", "refused_long", 9), `pc isn't available right now. ${refusedLongText("pc")} Reconnecting, attempt 9.`);
  assert.equal(lostText("pc", "relay", 3), "Could not reach Flockdeck Remote. Check that this device is online. Reconnecting, attempt 3.");
  assert.equal(lostText("pc", undefined, undefined), "Your sessions keep running there. If Flockdeck restarted, they start again with it. Reconnecting.");
  assert.equal(lostText("pc", "limit", 4), "Too many connections right now. Reconnecting, attempt 4.");
  assert.equal(
    lostText("pc", "lapsed", 2),
    "Flockdeck Remote's trial or subscription has ended for this account. Subscribe in Flockdeck on your desktop, under Settings > Remote and account. Reconnecting, attempt 2.",
  );
  assert.match(lostText("pc", "version", 1), /^This page and pc run different versions of Flockdeck\. Reload the page\./);
});

test("after Quit the window says the host was stopped, how to start it, and that its sessions come back", () => {
  const text = lostText("pc", undefined, 3, true);
  assert.match(text, /quit on pc/);
  assert.match(text, /sessions start again with it/);
  assert.match(text, /run flockdeck serve on pc/);
  assert.match(text, /attempt 3/);
  assert.doesNotMatch(text, /still running/);
});

test("after Quit the desktop window says to open it again, not to run serve", () => {
  assert.equal(inDesktopWindow("?window=app"), true);
  assert.equal(inDesktopWindow(""), false);
  const text = lostText("pc", undefined, 1, true, true);
  assert.match(text, /close this window and open Flockdeck/);
  assert.doesNotMatch(text, /flockdeck serve/);
});

test("the pairing spec quotes what a failed pairing says", () => {
  const spec = readFileSync(new URL("../../../../docs/channel.md", import.meta.url), "utf8");
  assert.ok(spec.includes(`"${linkFailed}"`));
});

test("an emailed link is read from its own page, which the address then leaves", () => {
  const code = "fdm_" + toBase64url(fill(16, 5));
  let now = "";
  const history = { replaceState: (_: unknown, __: string, url: string) => void (now = url) };
  assert.equal(takeFragment({ hash: "#" + code, pathname: "/pair/email", search: "" }, history), "#" + code);
  assert.equal(now, "/");
  assert.equal(parseEmailFragment("#" + code), code);
  // Only on its page, and only a code of the relay's shape.
  assert.equal(takeFragment({ hash: "#" + code, pathname: "/", search: "" }, history), undefined);
  assert.equal(parseEmailFragment("#fdm_short"), undefined);
  assert.equal(parseEmailFragment(linkText), undefined);
});

/**
 * A relay whose email-pair socket mails links and lists the desktops. listed
 * is how the desktop answers a device asking whether its pinned key is still
 * listed: true or false, or "close" as a desktop from before the question.
 */
function emailRig(desktops = [{ id: "h1", name: "build-01" }], listed: boolean | "close" = true) {
  const asked: Record<string, any>[] = [];
  const ch = fakeChannel();
  const rig = fakeRemote(
    async () => ch.channel,
    async () => ch.channel,
    async (first) => {
      asked.push(first);
      if ("request" in first) return { type: "sent", expiresAt: "2999-01-01T00:00:00Z" };
      return { type: "desktops", session: "s1", desktops, expiresAt: "2999-01-01T00:00:00Z" };
    },
  );
  ch.channel.onWrite = (b) => {
    if (dec(b).listed) return listed === "close" ? ch.channel.close() : ch.say({ listed });
    if (!dec(b).pair) return;
    ch.say({ pending: { routeId: "r1", routeToken: "tok-secret", machine: "build-01" } });
    ch.say({ verified: { role: "watch" } });
  };
  return { ...rig, ch, asked };
}

const settled = (p: EmailPairing) =>
  new Promise<EmailState>((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error(`never settled, at ${JSON.stringify(p.state)}`)), 2000);
    const check = (s: EmailState) => {
      if (s.step === "opening" || (s.step === "desktops" && s.desktops.some((d) => d.state.step === "pairing"))) return;
      clearTimeout(timer);
      resolve(s);
    };
    p.watch(check);
    check(p.state);
  });

test("a link asked for by email pairs this device with each desktop it names, as the device that asked", async () => {
  const { remote, db, opened, ch, asked } = emailRig();
  await askForLink(remote, " sam@example.com ");
  const state = await settled(openEmailLink(remote, "fdm_code", "phone"));
  const [request, open] = asked;
  assert.equal(request!.request.email, "sam@example.com");
  // The link opens with the secret kept when it was asked for.
  assert.equal(open!.open.bind, request!.request.bind);
  assert.equal(open!.open.link, "fdm_code");
  assert.deepEqual(opened, [["email-pair/connect", { session: "s1", host: "h1", fingerprint: toBase64url(fill(48, 9)) }]]);
  // No secret goes to the desktop.
  assert.deepEqual(dec(ch.sent[0]!), { pair: { name: "phone" } });
  assert.equal(state.step, "desktops");
  const done = (state as Extract<EmailState, { step: "desktops" }>).desktops[0]!.state;
  assert.equal(done.step, "done");
  assert.equal((done as { code: string[] }).code.length, 8);
  const pin = (await db.get("machines", hostId(print))) as Machine;
  assert.equal(pin.routeId, "r1");
  assert.deepEqual(pin.host, { mldsa: hostKeys.mldsa, ed25519: hostKeys.ed25519 });
  assert.ok(!JSON.stringify([...db.data.values()]).includes("tok-secret"));
  // The relay joined the connection the host's keys came from: the pin is
  // unconfirmed until the codes are compared here.
  assert.equal(pin.unconfirmed, true);
  await remote.vault.confirm(pin.id);
  const confirmed = (await db.get("machines", hostId(print))) as Machine;
  assert.equal(confirmed.unconfirmed, undefined);
  assert.equal(confirmed.routeId, "r1", "the rest of the pin stays");
});

/** Gives remote a pin for the rig's desktop, with an identity of its own. */
async function pin(remote: Remote, db: KeyValue) {
  const identity = await remote.vault.newIdentity(remote.secure, "phone");
  await db.put("machines", hostId(print), { ...identity, id: hostId(print), name: "kept", routeId: "old" });
}

test("a desktop that still lists this device's pinned key is not asked to add it again", async () => {
  for (const listed of [true, "close"] as const) {
    const { remote, db, ch } = emailRig(undefined, listed);
    await pin(remote, db);
    await askForLink(remote, "sam@example.com");
    const state = await settled(openEmailLink(remote, "fdm_code", "phone"));
    // Only the question: the fingerprint of the key pinned, and no pair request.
    assert.deepEqual(ch.sent.map(dec), [{ listed: toBase64url(fill(48, 9)) }], String(listed));
    assert.equal((state as Extract<EmailState, { step: "desktops" }>).desktops[0]!.state.step, "known", String(listed));
    assert.equal(((await db.get("machines", hostId(print))) as Machine).routeId, "old", String(listed));
  }
});

test("a desktop that removed this device pairs it again, in place of the old pin", async () => {
  const { remote, db, ch } = emailRig(undefined, false);
  await pin(remote, db);
  await askForLink(remote, "sam@example.com");
  const state = await settled(openEmailLink(remote, "fdm_code", "phone"));
  assert.deepEqual(ch.sent.map(dec), [{ listed: toBase64url(fill(48, 9)) }, { pair: { name: "phone" } }]);
  assert.equal((state as Extract<EmailState, { step: "desktops" }>).desktops[0]!.state.step, "done");
  assert.equal(((await db.get("machines", hostId(print))) as Machine).routeId, "r1");
});

test("a desktop with the most devices it can pair says so", async () => {
  const { remote, ch } = emailRig();
  ch.channel.onWrite = (b) => dec(b).pair && ch.say({ refused: { reason: "full" } });
  await askForLink(remote, "sam@example.com");
  const state = await settled(openEmailLink(remote, "fdm_code", "phone"));
  assert.deepEqual((state as Extract<EmailState, { step: "desktops" }>).desktops[0]!.state, { step: "failed", reason: "full" });
});

test("a link that opens nothing, or one this browser did not ask for, says to ask again", async () => {
  const { remote } = emailRig();
  // Nothing was asked for here, so there is no secret to open it with.
  assert.deepEqual(await settled(openEmailLink(remote, "fdm_code", "phone")), { step: "failed", reason: emailLinkGone });
  const refused = fakeRemote(
    async () => Promise.reject(codeError("x")),
    async () => Promise.reject(codeError("x")),
    async () => Promise.reject(new RelayError(4004)),
  ).remote;
  await refused.vault.keepBind(fill(32, 1));
  assert.deepEqual(await settled(openEmailLink(refused, "fdm_code", "phone")), { step: "failed", reason: emailLinkGone });
});

test("asking for a second link leaves the first one working on this device", async () => {
  const { remote, asked } = emailRig();
  await askForLink(remote, "sam@example.com");
  await askForLink(remote, "sam@example.com");
  const [first, second] = asked;
  // The relay binds each link to the secret it was asked with; the link opens with the one kept.
  assert.equal(second!.request.bind, first!.request.bind);
  assert.equal(toBase64url((await remote.vault.bind())!), first!.request.bind);
});

test("each refusal of a pairing by email says what happened and what to do next", () => {
  for (const [code, want] of [
    // An address the relay will not use is said to be the address, not the connection.
    [1008, /^Flockdeck cannot use that email address\. Check it and try again\.$/],
    [4004, /^This link no longer works\. Ask for a new one on this device\.$/],
    // On asking for a link and on opening one alike.
    [4008, /^Too many tries\. Wait a few minutes, then try again\.$/],
    [4010, /^Pairing by email is not available\. .*Pair a device/],
    [1011, /^Flockdeck Remote could not do that\. Try again in a few minutes\.$/],
    [1006, /^Could not reach Flockdeck Remote\. Check that this device is online, then try again\.$/],
  ] as const) {
    assert.match(emailRelayText(new RelayError(code)), want, String(code));
  }
});

test("the relay's email-pair socket answers once, and a close without an answer is its code", async () => {
  const sent: unknown[] = [];
  const ws: any = { send: (v: unknown) => sent.push(v), close: () => ws.onclose({ code: 1000 }) };
  let url = "";
  const ask = relayAsk("wss://relay.example/", (u) => ((url = u), ws));
  const asking = ask({ request: { email: "a@b.c" } });
  ws.onopen();
  assert.equal(url, "wss://relay.example/api/ide/v1/email-pair");
  assert.equal(sent[0], '{"request":{"email":"a@b.c"}}');
  ws.onmessage({ data: '{"type":"sent"}' });
  assert.deepEqual(await asking, { type: "sent" });

  const refused = ask({});
  ws.onclose({ code: 4008 });
  await assert.rejects(refused, (e: RelayError) => e.code === 4008);
});

test("a device paired by email is listed as added by email", () => {
  assert.equal(who("email", []), "email");
  assert.equal(noticeText({ id: "n1", kind: "email", device: "phone", by: "email", at: "" } as any, []), "phone was added by email.");
});

test("the pairing spec quotes what a pairing by email says", () => {
  const spec = readFileSync(new URL("../../../../docs/channel.md", import.meta.url), "utf8");
  assert.ok(spec.includes(`"${emailPairedText}"`));
});

test("a desktop paired by email with the name of another machine here is flagged", async () => {
  const { remote, db } = emailRig();
  await db.put("machines", "other", { id: "other", name: "build-01" });
  await askForLink(remote, "sam@example.com");
  const state = await settled(openEmailLink(remote, "fdm_code", "phone"));
  const done = (state as Extract<EmailState, { step: "desktops" }>).desktops[0]!.state;
  assert.equal(done.step, "done");
  assert.equal((done as { sameName: boolean }).sameName, true);
});

test("leaving a pairing by email stops it: no request reaches a desktop and nothing is kept", async () => {
  const { remote, db, ch } = emailRig();
  await askForLink(remote, "sam@example.com");
  let tunnelAsked!: () => void;
  const asked = new Promise<void>((r) => (tunnelAsked = r));
  let giveTunnel!: (t: Tunnel) => void;
  remote.tunnels = () => (tunnelAsked(), new Promise<Tunnel>((r) => (giveTunnel = r)));
  const pairing = openEmailLink(remote, "fdm_code", "phone");
  await asked;
  pairing.stop();
  giveTunnel(tunnel);
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(ch.sent.length, 0);
  assert.equal(await db.get("machines", hostId(print)), undefined);

  // Stopped while the relay has not answered, it waits on nothing.
  const slow = emailRig();
  await askForLink(slow.remote, "sam@example.com");
  slow.remote.ask = () => new Promise(() => {});
  const waiting = openEmailLink(slow.remote, "fdm_code", "phone");
  waiting.stop();
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(waiting.state.step, "opening");
  assert.equal(slow.opened.length, 0);
});

test("the note after asking for a link by email names the account as the email does", () => {
  assert.match(linkSentText, /a Flockdeck Remote account/);
});

/** A storage manager that records what it is asked. persisted says whether it keeps the page's storage already. */
function fakePersistence(persisted: () => Promise<boolean>, persist: () => Promise<boolean> = async () => true) {
  const asked: string[] = [];
  const persistence: Persistence = {
    persisted: () => (asked.push("persisted"), persisted()),
    persist: () => (asked.push("persist"), persist()),
  };
  return { asked, persistence };
}

/** Lets what a vault started without waiting run to its end. */
const drained = () => new Promise((r) => setTimeout(r, 0));

/** Pairs by link to the end, over a vault with persistence in place of the rig's. */
async function pairByLink(persistence: Persistence) {
  const rig = pairingRig();
  const p = startPairing({ ...rig.remote, vault: createVault(rig.db, persistence) }, link, "Work laptop");
  await reach(p, "code");
  rig.ch.say({ verified: { role: "watch" } });
  await p.matches();
  await reach(p, "done");
  return rig;
}

test("a finished pairing, by link or by email, asks the browser to keep the desktops", async () => {
  const byLink = fakePersistence(async () => false);
  await pairByLink(byLink.persistence);
  await drained();
  assert.deepEqual(byLink.asked, ["persisted", "persist"]);

  const byEmail = fakePersistence(async () => false);
  const { remote, db } = emailRig();
  const kept = { ...remote, vault: createVault(db, byEmail.persistence) };
  await askForLink(kept, "sam@example.com");
  const state = await settled(openEmailLink(kept, "fdm_code", "phone"));
  assert.equal((state as Extract<EmailState, { step: "desktops" }>).desktops[0]!.state.step, "done");
  await drained();
  assert.deepEqual(byEmail.asked, ["persisted", "persist"]);
});

test("a pairing finishes whatever the browser's storage manager does", async () => {
  const never = () => new Promise<boolean>(() => {});
  const managers: [string, Persistence][] = [
    ["persisted rejects", fakePersistence(() => Promise.reject(new Error("no"))).persistence],
    ["persist rejects", fakePersistence(async () => false, () => Promise.reject(new Error("no"))).persistence],
    ["persist throws", fakePersistence(async () => false, () => { throw new TypeError("illegal invocation"); }).persistence],
    ["persisted never answers", fakePersistence(never).persistence],
    ["persist never answers", fakePersistence(async () => false, never).persistence],
  ];
  for (const [what, persistence] of managers) {
    const rig = await pairByLink(persistence);
    assert.equal((await rig.remote.vault.machines()).length, 1, what);
  }
});

test("on load the browser is asked to keep the desktops only when some are paired and it may still clear them", async () => {
  const cases: [string, number, boolean, string[]][] = [
    ["paired, not kept", 1, false, ["persisted", "persist"]],
    ["paired, kept already", 1, true, ["persisted"]],
    ["nothing paired", 0, false, []],
  ];
  for (const [what, paired, persisted, asked] of cases) {
    const db = memoryKeyValue();
    for (let i = 0; i < paired; i++) await db.put("machines", `m${i}`, { id: `m${i}` });
    const fake = fakePersistence(async () => persisted);
    await createVault(db, fake.persistence).keep();
    assert.deepEqual(fake.asked, asked, what);
  }
  // Storage closed to the page: the list says so, and keep adds nothing to it.
  const closed: KeyValue = { ...memoryKeyValue(), all: () => Promise.reject(new Error("closed")) };
  const fake = fakePersistence(async () => false);
  await createVault(closed, fake.persistence).keep();
  assert.deepEqual(fake.asked, []);
});

test("a browser without both storage manager calls has no persistence, and one with both is called as the browser requires", async () => {
  for (const storage of [undefined, {}, { persist: async () => true }, { persisted: async () => false }]) {
    assert.equal(browserPersistence(storage), undefined, JSON.stringify(storage));
  }
  const calls: string[] = [];
  const storage = {
    persisted(this: unknown) { calls.push(this === storage ? "persisted" : "unbound"); return Promise.resolve(false); },
    persist(this: unknown) { calls.push(this === storage ? "persist" : "unbound"); return Promise.resolve(true); },
  };
  const found = browserPersistence(storage)!;
  await found.persisted();
  await found.persist();
  assert.deepEqual(calls, ["persisted", "persist"], "called on the storage manager, as the browser requires");
});
