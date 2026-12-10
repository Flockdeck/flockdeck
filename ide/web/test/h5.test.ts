import { test } from "node:test";
import assert from "node:assert/strict";
import type { PendingRequest } from "../../proto/ts/proto.ts";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { grantReady } from "../src/devices/model.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { granting } from "../src/net/remote/grant.ts";
import type { Bytes, Secure } from "../src/net/remote/secure.ts";
import { toBase64url } from "../src/net/remote/text.ts";
import type { Machine, Vault } from "../src/net/remote/vault.ts";
import type { Transport } from "../src/net/transport.ts";
import { body, browserNotifier, title, type Notifier } from "../src/notify/notify.ts";
import { card, dialogChoices, settled, shown, visible } from "../src/phone/cards/model.ts";

const request = (extra: Partial<PendingRequest>): PendingRequest => ({
  id: "r1", sessionId: "s1", kind: "permission", toolName: "Edit", toolInput: {}, openedAt: "2026-12-05T10:00:00Z", outcome: "open", ...extra,
});

const settle = () => new Promise((r) => setTimeout(r, 20));

test("an edit card shows the whole call", () => {
  const c = card(request({ toolInput: { file_path: "C:\\work\\src\\submit.ts", old_string: "a", new_string: "b\nc", replace_all: true } }), "C:\\work");
  assert.equal(c.title, "Edit src/submit.ts");
  assert.equal(c.canAllow, true);
  assert.deepEqual(c.parts[0]!.lines!.map((l) => l.sign + l.text), ["−a", "+b", "+c"]);
  assert.deepEqual(c.parts[1], { label: "replace_all", text: "true" });
  // A path that climbs out is not shortened.
  assert.equal(card(request({ toolName: "Read", toolInput: { file_path: "/w/../etc/x" } }), "/w").title, "Read /w/../etc/x");
});

test("a card too large to show whole offers no Allow", () => {
  for (const r of [
    request({ toolName: "Bash", toolInput: { command: "echo" }, truncated: true }),
    request({ kind: "plan", toolName: "ExitPlanMode", toolInput: { plan: "1." }, truncated: true }),
    request({ kind: "question", toolName: "AskUserQuestion", toolInput: {}, truncated: true }),
  ]) {
    const c = card(r);
    assert.equal(c.canAllow, false);
    assert.ok(c.note);
  }
});

test("text cannot hide or reorder itself on a card", () => {
  assert.equal(visible("rm \u202e x\r\u001b[2K\n\tok"), "rm \\u{202e} x\\u{d}\\u{1b}[2K\n\tok");
});

test("only one single-choice question gets buttons", () => {
  const one = { question: "When?", options: [{ label: "Now", description: "d" }, { label: "Later" }] };
  const ask = (questions: unknown[]) => card(request({ kind: "question", toolName: "AskUserQuestion", toolInput: { questions } }));
  assert.deepEqual(ask([one]).question!.choices.map((c) => c.value), ["Now", "Later"]);
  assert.equal(ask([{ ...one, multiSelect: true }]).question, undefined);
  assert.equal(ask([one, one]).question, undefined);
});

test("an answer is never called approved", () => {
  const mine = { decision: "allow" as const, at: "11:24:06" };
  const sent = settled(request({ outcome: "sent" }), "Edit x", mine)!;
  assert.equal(sent.heading, "Sent 11:24:06");
  assert.doesNotMatch(sent.lines.join(" "), /approved/i);
  const done = settled(request({ outcome: "confirmed" }), "Edit x", mine, "11:24:07")!;
  assert.deepEqual(done.lines, ["Edit x ran."]);
  assert.doesNotMatch(done.lines.join(" "), /approved/i);
  assert.equal(settled(request({}), "x", undefined), undefined);
  assert.match(settled(request({ outcome: "unused" }), "x", mine)!.lines[0]!, /not used/);
});

test("a card left past the hold says it timed out and what Claude was told", () => {
  const s = settled(request({ outcome: "timedOut" }), "Bash: go test ./...", undefined)!;
  assert.equal(s.heading, "Timed out");
  assert.match(s.lines.join(" "), /10 minutes: Bash: go test \.\/\.\.\./);
  assert.match(s.lines.join(" "), /still asking in the terminal/);
  assert.equal(s.tone, "closed");
  // A session that ended or restarted is not said to be still asking.
  const gone = settled(request({ outcome: "expired" }), "x", undefined)!;
  assert.doesNotMatch(gone.lines.join(" "), /still/);
});

test("a screen keeps the requests it has seen", () => {
  const list = [request({ id: "a", outcome: "confirmed" }), request({ id: "b" }), request({ id: "c", outcome: "expired" }), request({ id: "d", sessionId: "s2" })];
  assert.deepEqual(shown(list, "s1", new Set(["c"])).map((r) => r.id), ["b", "c"]);
});

test("the dialog's choices are read from the terminal, or not at all", () => {
  const screen = [
    "│ Edit file                     │",
    "│ 1. not a choice               │",
    "│ Do you want to make this edit to submit.ts? │",
    "│ ❯ 1. Yes                      │",
    "│   2. Yes, allow all edits during this session (shift+tab) │",
    "│   3. No, and tell Claude what to do differently (esc)     │",
    "",
  ];
  assert.deepEqual(dialogChoices(screen).map((c) => c.key), ["1", "2", "3"]);
  assert.deepEqual(dialogChoices(["1. one", "2. two"]), []);
});

test("the window follows requests, and its answer stays sent until the host says more", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Validate", { state: "working" });
  host.requests.push(request({ id: "r1", sessionId: s.id }));
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  await settle();
  assert.equal(app.state.requests.length, 1);
  await app.answer("r1", { decision: "allow", at: "now" });
  await settle();
  assert.equal(app.state.requests[0]!.outcome, "sent");
  host.setRequest("r1", { outcome: "confirmed" });
  await settle();
  assert.equal(app.state.requests[0]!.outcome, "confirmed");
  // An answer the host refuses is not remembered as sent.
  await assert.rejects(app.answer("r1", { decision: "deny", at: "later" }));
  assert.equal(app.state.answers["r1"]!.decision, "allow");
});

test("notices follow this client's settings, and the browser's says nothing about the work", async () => {
  const made: [string, NotificationOptions | undefined][] = [];
  class Fake {
    static permission = "granted";
    onclick: (() => void) | null = null;
    constructor(t: string, o?: NotificationOptions) {
      made.push([t, o]);
    }
    close() {}
  }
  assert.equal(browserNotifier(Fake as unknown as typeof Notification).show(), true);
  assert.deepEqual([made[0]![0], made[0]![1]!.body], [title, body]);
  assert.deepEqual([title, body], ["Flockdeck", "Something needs you"]);
  assert.equal(browserNotifier(undefined).show(), false);

  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Secret name", { state: "working" });
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  let shownCount = 0;
  const notifier: Notifier = { permission: () => "granted", ask: async () => "granted", show: () => (shownCount++, true) };
  app.notifier = notifier;
  await settle();
  app.setNotify({ inApp: false, browser: true });
  host.setSession(s.id, { state: "waiting" });
  await settle();
  assert.equal(app.state.toast, undefined);
  assert.equal(shownCount, 1);
});

test("the passkey cannot be started until the codes are ticked, and Grant says what is missing", () => {
  const base = { needsCode: true, hasCode: true, ticked: false, needsPasskey: true, hasProof: false };
  const both = "Tick the box and use your passkey first";
  assert.deepEqual(grantReady(base), { passkey: false, grant: false, whyNotGrant: both });
  assert.deepEqual(grantReady({ ...base, hasProof: true }), { passkey: false, grant: false, whyNotGrant: "Tick the box first" });
  assert.deepEqual(grantReady({ ...base, ticked: true }), { passkey: true, grant: false, whyNotGrant: "Use your passkey first" });
  assert.deepEqual(grantReady({ ...base, ticked: true, hasProof: true }), { passkey: true, grant: true, whyNotGrant: undefined });
  // This computer: the tick alone, and no passkey is mentioned.
  assert.deepEqual(grantReady({ ...base, needsPasskey: false }), { passkey: false, grant: false, whyNotGrant: "Tick the box first" });
  assert.deepEqual(grantReady({ ...base, ticked: true, needsPasskey: false }), { passkey: true, grant: true, whyNotGrant: undefined });
  // A link made from a remote device: no code to compare, only the passkey.
  assert.deepEqual(grantReady({ ...base, needsCode: false }), { passkey: true, grant: false, whyNotGrant: "Use your passkey first" });
});

test("a grant is signed over the code that was shown", async () => {
  const fill = (n: number, v: number): Bytes => new Uint8Array(n).fill(v);
  let signed: Parameters<Secure["grantMessage"]>[0] | undefined;
  const secure = {
    safetyCode: () => ["11111"],
    fingerprint: () => fill(48, 9),
    publicKeys: () => ({ mldsa: fill(1, 1), ed25519: fill(1, 1), fingerprint: fill(48, 5) }),
    grantMessage: (g: Parameters<Secure["grantMessage"]>[0]) => ((signed = g), fill(4, 1)),
    signGrant: () => fill(2, 2),
  } as unknown as Secure;
  const vault = { open: async () => fill(32, 3), sign: () => async () => fill(64, 4).buffer } as unknown as Vault;
  const machine = { id: toBase64url(fill(48, 7)), host: {}, seed: {}, edPublic: fill(32, 1) } as unknown as Machine;
  let asked: PublicKeyCredentialRequestOptions | undefined;
  const g = granting(secure, vault, machine, {
    get: async (o) => {
      asked = o!.publicKey;
      const b = fill(3, 8).buffer;
      return { response: { authenticatorData: b, clientDataJSON: b, signature: b } } as unknown as Credential;
    },
  });
  const calls: [string, unknown][] = [];
  const transport = {
    call: async (method: string, params: unknown) => {
      calls.push([method, params]);
      return method === "devices.keys"
        ? { mldsa: toBase64url(fill(8, 1)), ed25519: toBase64url(fill(32, 2)) }
        : { nonce: toBase64url(fill(32, 6)), passkeyId: toBase64url(fill(4, 4)) };
    },
  } as unknown as Transport;

  const target = await g.target(transport, "d1");
  assert.deepEqual(target.code, ["11111"]);
  const proof = await g.prove(transport, "devices.setRole", "owner", target);
  assert.deepEqual(calls[1], ["devices.grantChallenge", { method: "devices.setRole", id: "d1", role: "owner" }]);
  assert.deepEqual(signed!.target, fill(48, 9));
  assert.deepEqual(signed!.host, fill(48, 7));
  assert.deepEqual(signed!.device, fill(48, 5));
  assert.equal(asked!.userVerification, "required");
  assert.equal((asked!.challenge as ArrayBuffer).byteLength, 48);
  assert.equal(proof.mldsaSignature, toBase64url(fill(2, 2)));
});

test("a passkey that does not confirm says so plainly, not in the browser's words", async () => {
  const fill = (n: number, v: number): Bytes => new Uint8Array(n).fill(v);
  const secure = {
    publicKeys: () => ({ mldsa: fill(1, 1), ed25519: fill(1, 1), fingerprint: fill(48, 5) }),
    grantMessage: () => fill(4, 1),
  } as unknown as Secure;
  const vault = { open: async () => fill(32, 3) } as unknown as Vault;
  const machine = { id: toBase64url(fill(48, 7)), host: {}, seed: {}, edPublic: fill(32, 1) } as unknown as Machine;
  const transport = {
    call: async () => ({ nonce: toBase64url(fill(32, 6)), passkeyId: toBase64url(fill(4, 4)) }),
  } as unknown as Transport;
  const raw = "The operation either timed out or was not allowed. See: https://www.w3.org/TR/webauthn-2/#sctn-privacy-considerations-client.";
  const failing = (e: unknown) => granting(secure, vault, machine, { get: async () => Promise.reject(e) });

  for (const e of [new DOMException(raw, "NotAllowedError"), new DOMException("x", "AbortError")]) {
    await assert.rejects(failing(e).prove(transport, "devices.startPairing"), (err: Error) => {
      assert.doesNotMatch(err.message, /w3\.org|operation either/);
      assert.match(err.message, /not confirmed/);
      assert.match(err.message, /Nothing changed/);
      assert.match(err.message, /try again/i);
      return true;
    });
  }
  await assert.rejects(failing(new DOMException("weird", "InvalidStateError")).prove(transport, "devices.startPairing"), (err: Error) => {
    assert.doesNotMatch(err.message, /weird/);
    assert.match(err.message, /Nothing changed/);
    assert.match(err.message, /pair this device again/);
    return true;
  });
  const none = granting(secure, vault, machine, { get: async () => null });
  await assert.rejects(none.prove(transport, "devices.startPairing"), /not confirmed/);
});

// A dismissed question or plan is not something Claude would run.
test("a denial in flight says what Claude does without it", () => {
  const deny = { decision: "deny" as const, at: "11:24:06" };
  const dismiss = { decision: "dismiss" as const, at: "11:24:06" };
  assert.match(settled(request({ outcome: "deniedSent" }), "Edit x", deny)!.lines[1]!, /does not run it/);
  const q = settled(request({ outcome: "deniedSent", kind: "question" }), "x", dismiss)!;
  assert.deepEqual(q.lines, ["Dismiss: the question", "If it arrives in time, Claude carries on without it."]);
});
