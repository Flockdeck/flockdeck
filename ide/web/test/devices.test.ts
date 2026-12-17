// Pairing and granting access: when Grant can be pressed, what the passkey
// signs, what a failed passkey says, and how the desk shows it.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { comparedText, Grant } from "../src/devices/Grant.tsx";
import { addedByEmail, compareThenOwner, grantReady, pairsAgainByEmail, timeLeft } from "../src/devices/model.ts";
import { DevicesButton } from "../src/devices/DevicesButton.tsx";
import { DevicesPage } from "../src/devices/Devices.tsx";
import { qrPath } from "../src/devices/QRCode.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { granting } from "../src/net/remote/grant.ts";
import type { Bytes, Secure } from "../src/net/remote/secure.ts";
import { toBase64url } from "../src/net/remote/text.ts";
import type { Machine, Vault } from "../src/net/remote/vault.ts";
import type { Transport } from "../src/net/transport.ts";
import { button, mount, settled, until } from "./dom.ts";

const fill = (n: number, v: number): Bytes => new Uint8Array(n).fill(v);

test("a pairing link the browser will not copy says so", async (t) => {
  const app = deskController(createClient(new FakeHost().connect), memoryStorage());
  t.after(() => app.dispose());
  const call = app.transport.call.bind(app.transport);
  app.transport.call = (async (method: string, params: unknown) =>
    method === "devices.startPairing" ? { url: "https://pair.example/#k", expiresAt: new Date(Date.now() + 60_000).toISOString() } : call(method as never, params as never)) as typeof call;
  const was = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async () => Promise.reject(new Error("denied")) } });
  t.after(() => (was ? Object.defineProperty(navigator, "clipboard", was) : delete (navigator as { clipboard?: unknown }).clipboard));
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Grant, { ask: { kind: "link" }, onClose: () => {} })));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Make link").click());
  await settled(() => button(view.root, "Copy link").click());
  assert.match(view.root.textContent ?? "", /The browser did not allow copying/);
});

test("the pairing link dialog draws the host's QR code, square by square inside a quiet zone", async (t) => {
  // Each row's dark runs are one rectangle, four squares in from the edge.
  assert.equal(qrPath(["1101", "0011"]), "M4 4h2v1h-2zM7 4h1v1h-1zM6 5h2v1h-2z");
  const rows = ["1111111", "1000001", "1011101", "1011101", "1011101", "1000001", "1111111"];
  const app = deskController(createClient(new FakeHost().connect), memoryStorage());
  t.after(() => app.dispose());
  const call = app.transport.call.bind(app.transport);
  app.transport.call = (async (method: string, params: unknown) =>
    method === "devices.startPairing" ? { url: "https://pair.example/#k", expiresAt: new Date(Date.now() + 60_000).toISOString(), qr: rows } : call(method as never, params as never)) as typeof call;
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Grant, { ask: { kind: "link" }, onClose: () => {} })));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Make link").click());
  const svg = view.root.querySelector("svg.qr-code")!;
  assert.equal(svg.getAttribute("aria-label"), "QR code of the pairing link");
  assert.equal(svg.getAttribute("viewBox"), "0 0 15 15");
  assert.equal(svg.querySelector("path")!.getAttribute("d"), qrPath(rows));
  assert.match(view.root.textContent ?? "", /https:\/\/pair\.example\/#k/);
});

test("a pairing link counts down, and once it has expired offers a new code", { timeout: 20000 }, async (t) => {
  assert.equal(timeLeft("2026-12-11T10:10:00Z", Date.parse("2026-12-11T10:00:00Z")), "10:00");
  assert.equal(timeLeft("2026-12-11T10:10:00Z", Date.parse("2026-12-11T10:09:59.2Z")), "0:01");
  assert.equal(timeLeft("2026-12-11T10:10:00Z", Date.parse("2026-12-11T10:10:00Z")), undefined);
  const host = new FakeHost();
  host.pairingFor = 1500;
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const made: unknown[] = [];
  const call = app.transport.call.bind(app.transport);
  app.transport.call = ((method: string, params: unknown) => (method === "devices.startPairing" && made.push(params), call(method as never, params as never))) as typeof call;
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Grant, { ask: { kind: "link" }, onClose: () => {} })));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Make link").click());
  // The code comes first, large, with the link and Copy link after it.
  assert.ok(view.root.querySelector(".dialog h2")!.nextElementSibling!.matches("svg.qr-code-large"));
  assert.match(view.root.querySelector("[role=timer]")!.textContent!, /^Works once\. Expires in 0:0[12]\.$/);
  button(view.root, "Copy link");
  await until(() => view.root.textContent!.includes("This link has expired."), 5000);
  assert.ok(view.root.querySelector("svg.qr-code") === null, "an expired code is not shown to be scanned");
  await settled(() => button(view.root, "New link").click());
  await until(() => !!view.root.querySelector("svg.qr-code"));
  assert.equal(made.length, 2);
});

test("when a device opens the pairing link, the dialog moves on to its safety code", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(DevicesPage, {})));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Pair a device").click());
  await settled(() => button(view.root, "Make link").click());
  await until(() => !!view.root.querySelector("svg.qr-code"));
  await settled(() => host.pairDevice("Pixel"));
  await until(() => view.root.querySelector(".dialog h2")?.textContent === 'Verify "Pixel"?', 5000);
  assert.match(view.root.textContent!, /12345/, "its safety code is shown to compare");
  // What Watch means is said before it is granted, with Owner as the next step.
  assert.ok(view.root.querySelector(".dialog")!.textContent!.includes("It will see sessions but not answer Claude, type or change settings. You can make it an Owner next."));
  // Verified, it can watch; making it an Owner, to answer Claude from it, comes next, and Cancel leaves it Watch.
  const tick = () => settled(() => [...view.root.querySelectorAll<HTMLLabelElement>(".dialog label")].find((l) => l.textContent === "The codes match")!.click());
  await tick();
  await settled(() => button(view.root.querySelector<HTMLElement>(".dialog")!, "Verify").click());
  await until(() => view.root.querySelector(".dialog h2")?.textContent === 'Make "Pixel" an Owner?', 5000);
  assert.equal(host.devices.find((d) => d.name === "Pixel")!.pending, undefined, "it is verified");
  // The phone has opened the machine by now, so the code it showed is gone: it is not asked for again.
  const dialog = view.root.querySelector<HTMLElement>(".dialog")!;
  assert.ok(dialog.textContent!.includes(comparedText));
  assert.ok(![...dialog.querySelectorAll("label")].some((l) => l.textContent === "The codes match"), "no second comparison");
  assert.equal(button(dialog, "Grant access").getAttribute("aria-disabled"), null, "Grant access is ready");
  await settled(() => button(view.root.querySelector<HTMLElement>(".dialog")!, "Cancel").click());
  assert.ok(view.root.querySelector(".dialog") === null);
  assert.equal(host.devices.find((d) => d.name === "Pixel")!.role, "watch");
  // Make Owner later, from the list, compares the codes again.
  await settled(() => button(view.root, "Make Owner...").click());
  const later = view.root.querySelector<HTMLElement>(".dialog")!;
  assert.ok([...later.querySelectorAll("label")].some((l) => l.textContent === "The codes match"));
  assert.ok(!later.textContent!.includes(comparedText));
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

test("Allow pairing by email shows the host's setting, turns it off and on, and says why the host refused", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(DevicesPage, {})));
  t.after(() => view.unmount());
  const toggle = () =>
    [...view.root.querySelectorAll<HTMLInputElement>('input[role="switch"]')].find((i) => i.parentElement!.textContent === "Allow pairing by email");
  await until(() => toggle()?.checked === true);

  await settled(() => toggle()!.click());
  await until(() => !host.emailPairing && toggle()?.checked === false);

  host.local = false;
  await settled(() => toggle()!.click());

  // An Owner device refused at the computer is told why, not that it can only watch.
  await until(() => /only at the machine itself/.test(view.root.querySelector(".devices-email")?.textContent ?? ""));
  assert.equal(host.emailPairing, false);

  host.local = true;
  await settled(() => toggle()!.click());
  await until(() => host.emailPairing && toggle()?.checked === true);
  assert.doesNotMatch(view.root.querySelector(".devices-email")!.textContent!, /only at the machine itself/, "a later success clears the error");
});

test("a device paired by email is made an Owner at the machine only with the fingerprint of the code compared", async (t) => {
  const host = new FakeHost();
  const d = host.emailDevice("Pixel");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");

  // The host's rules: not from another device, and not without the code's fingerprint.
  host.local = false;
  await assert.rejects(app.transport.call("devices.setRole", { id: d.id, role: "owner", fingerprint: d.fingerprint }), /at the machine/);
  host.local = true;
  await assert.rejects(app.transport.call("devices.setRole", { id: d.id, role: "owner" }), /compare the device's safety code/);
  assert.equal(host.devices[0]!.role, "watch");

  const view = await mount(h(App.Provider, { value: app }, h(DevicesPage, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.textContent?.includes(compareThenOwner));
  await settled(() => button(view.root, `${compareThenOwner}...`).click());
  await until(() => view.root.querySelector(".dialog h2")?.textContent === compareThenOwner);
  assert.match(view.root.querySelector(".dialog")!.textContent!, /24680/, "its safety code is shown to compare");
  await settled(() => view.root.querySelector<HTMLInputElement>('.dialog input[type="checkbox"]')!.click());
  await settled(() => button(view.root, "Grant access").click());
  await until(() => host.devices[0]!.role === "owner");
  assert.equal(host.devices[0]!.needsCode, undefined, "the code counts as compared");
});

test("a device paired by email is listed as added by email until it is confirmed at the machine, and stays Watch", async (t) => {
  const host = new FakeHost();
  const d = host.emailDevice("Pixel");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  host.local = false;
  await assert.rejects(app.transport.call("devices.confirm", { id: d.id, fingerprint: d.fingerprint }), /at the machine/);
  host.local = true;

  const view = await mount(h(App.Provider, { value: app }, h(DevicesPage, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.textContent?.includes(`(${addedByEmail})`));
  await settled(() => button(view.root, "Confirm...").click());
  await until(() => view.root.querySelector(".dialog h2")?.textContent === `Confirm "Pixel"?`);
  assert.match(view.root.querySelector(".dialog")!.textContent!, /24680/, "its safety code is shown to compare");
  await settled(() => button(view.root, "Confirm").click());
  assert.equal(host.devices[0]!.needsCode, true, "nothing is confirmed before the box is ticked");
  await settled(() => view.root.querySelector<HTMLInputElement>('.dialog input[type="checkbox"]')!.click());
  await settled(() => button(view.root, "Confirm").click());
  await until(() => host.devices[0]!.needsCode === undefined);
  assert.equal(host.devices[0]!.role, "watch");
  await until(() => !view.root.textContent?.includes(`(${addedByEmail})`));
});

test("the notice of a device added by email offers Remove, which asks to revoke that device", async (t) => {
  const host = new FakeHost();
  host.emailDevice("Pixel");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(DevicesButton, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.textContent?.includes("Pixel was added by email."));
  await settled(() => button(view.root, "Remove...").click());
  await until(() => view.root.querySelector(".dialog h2")?.textContent === `Revoke "Pixel"?`);
  assert.match(view.root.querySelector(".dialog")!.textContent!, /can come back only by pairing again/);
});

test("revoking a device paired by email says it can pair again that way, and turns email pairing off from the dialog", async (t) => {
  const host = new FakeHost();
  host.pairDevice("Laptop");
  host.devices[0]!.pending = false;
  host.emailDevice("Pixel");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(DevicesPage, {})));
  t.after(() => view.unmount());
  const dialog = () => view.root.querySelector(".dialog")?.textContent ?? "";
  const revoke = async (name: string) => {
    const row = [...view.root.querySelectorAll("tbody tr")].find((tr) => tr.querySelector("td")?.textContent?.startsWith(name));
    await settled(() => button(row as HTMLElement, "Revoke...").click());
    await until(() => view.root.querySelector(".dialog h2")?.textContent === `Revoke "${name}"?`);
  };
  await until(() => !!view.root.textContent?.includes("Pixel"));

  await revoke("Laptop");
  assert.ok(!dialog().includes(pairsAgainByEmail), "not for a device paired by link");
  await settled(() => button(view.root.querySelector(".dialog")!, "Cancel").click());

  await revoke("Pixel");
  assert.ok(dialog().includes(pairsAgainByEmail));
  await settled(() => button(view.root.querySelector(".dialog")!, "Turn off email pairing").click());
  await until(() => !host.emailPairing && !dialog().includes(pairsAgainByEmail));
  assert.equal(view.root.querySelector(".dialog h2")?.textContent, `Revoke "Pixel"?`, "the revoke is still asked");
});

test("with remote access off, Devices says so with the way to Remote and account, and Pair a device says why it waits", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.remote = { ...host.remote, enabled: false, connected: false };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(DevicesPage, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Remote access is off"));
  const pair = button(view.root, "Pair a device");
  assert.equal(pair.getAttribute("aria-disabled"), "true");
  assert.match(view.root.querySelector(`[id="${pair.getAttribute("aria-describedby")}"]`)!.textContent!, /Settings > Remote and account/);
  await settled(() => button(view.root, "Remote and account").click());
  assert.equal(app.state.settingsPage, "remote");
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "settings")), "Settings is open there");
});

test("a device notice is read out from a region on the page before it", async (t) => {
  const host = new FakeHost();
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(DevicesButton, {})));
  t.after(() => view.unmount());
  await settled();
  const region = view.root.querySelector('[role="status"]')!;
  assert.equal(region.textContent, "", "an empty region waits");
  await settled(() => host.emailDevice("Pixel"));
  await until(() => region.textContent === "Pixel was added by email.", 5000);
  assert.ok(region.isConnected);
});

test("pairing says what a safety code is where it first comes up, and a Team with no helpers says what a manager is", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(Grant, { ask: { kind: "link" }, onClose: () => {} })));
  t.after(() => view.unmount());
  await settled();
  assert.match(view.root.textContent!, /The device then shows a safety code: when it matches the one shown here, the device is yours/);
  const { noHelpersText } = await import("../src/team/TeamTab.tsx");
  assert.match(noHelpersText, /started by a manager \(a session whose role can start helpers\)/);
});

test("revoking or making Watch the device in use says what is lost and the way back", async (t) => {
  const { lowerSelfText, revokeSelfText } = await import("../src/devices/Devices.tsx");
  const host = new FakeHost();
  // The first device is the one in use.
  host.pairDevice("This phone");
  host.devices[0]!.pending = false;
  host.devices[0]!.role = "owner";
  host.pairDevice("Laptop");
  host.devices[1]!.pending = false;
  host.devices[1]!.role = "owner";
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(DevicesPage, {})));
  t.after(() => view.unmount());
  const dialog = () => view.root.querySelector(".dialog")?.textContent ?? "";
  const ask = async (name: string, action: string) => {
    const row = [...view.root.querySelectorAll("tbody tr")].find((tr) => tr.querySelector("td")?.textContent?.startsWith(name));
    await settled(() => button(row as HTMLElement, action).click());
    await until(() => !!view.root.querySelector(".dialog"));
  };
  await until(() => !!view.root.textContent?.includes("Laptop"));
  for (const [action, text] of [["Revoke...", revokeSelfText(app.machine)], ["Make Watch...", lowerSelfText(app.machine)]] as const) {
    await ask("This phone", action);
    assert.ok(dialog().includes(text), dialog());
    await settled(() => button(view.root.querySelector(".dialog")!, "Cancel").click());
    await ask("Laptop", action);
    assert.ok(!dialog().includes(text), "not for another device");
    await settled(() => button(view.root.querySelector(".dialog")!, "Cancel").click());
  }
  assert.match(revokeSelfText("build-01"), /pair it from build-01 or an Owner device/);
  assert.match(lowerSelfText("build-01"), /open Settings > Devices on build-01 or another Owner device/);
});
