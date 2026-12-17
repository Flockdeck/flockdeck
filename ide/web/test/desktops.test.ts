// Settings > Remote and account, drawn against the fake host: the desktops on
// the account and the join code.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { relayHint, Remote } from "../src/settings/Remote.tsx";
import { qrPath } from "../src/devices/QRCode.tsx";
import { button, mount, settled, window, isOff } from "./dom.ts";

async function open(t: { after(f: () => void): void }, host = new FakeHost()) {
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Remote, {})));
  t.after(() => void view.unmount());
  // Loading shows nothing at first, so the wait is for the list itself.
  for (let i = 0; i < 50 && !view.root.querySelector("[data-desktop]"); i++) await settled();
  return { host, root: view.root, text: () => document.body.textContent ?? "" };
}

const called = (host: FakeHost, method: string) => host.calls.filter((c) => c.method === method);

test("the account shows what 1.0 has: no sign-on, pairing by email, browsers or relay pages", async (t) => {
  const { root, text } = await open(t);
  for (const gone of ["Single sign-on", "Pair by email", "browser", "Manage account", "Sign in", "Send invite", "Invite by email"]) {
    assert.ok(!text().includes(gone), `still shows ${gone}`);
  }
  // The desktops are listed, each by name; no count repeats the list.
  assert.ok(text().includes("build-01") && text().includes("lab-02"), text());
  assert.equal(root.querySelectorAll("a[target=_blank]").length, 0);
});

test("a desktop is removed after a yes, and only it, and the focus goes on to the next row", async (t) => {
  const { host, root, text } = await open(t);
  assert.ok(text().includes("build-01"), text());
  assert.ok(text().includes("This desktop"), text());
  const row = [...root.querySelectorAll("li")].find((li) => li.textContent?.includes("lab-02"))!;
  // Each row's Remove says which desktop it removes.
  assert.ok(button(row as HTMLElement, "Remove...").getAttribute("aria-label") === "Remove lab-02");
  button(row as HTMLElement, "Remove...").focus();
  await settled(() => button(row as HTMLElement, "Remove...").click());
  assert.ok(text().includes("The desktops and devices it added stay."), text());
  await settled(() => button(document.body as HTMLElement, "Cancel").click());
  assert.equal(called(host, "remote.removeDesktop").length, 0);

  await settled(() => button(row as HTMLElement, "Remove...").click());
  await settled(() => button(document.querySelector(".dialog") as HTMLElement, "Remove").click());
  assert.deepEqual(called(host, "remote.removeDesktop").map((c) => c.params), [{ id: "lab" }]);
  assert.ok(!root.textContent?.includes("lab-02"), root.textContent ?? "");
  await settled();
  const near = document.activeElement as HTMLElement;
  assert.ok(near.closest("[data-desktop]") !== null && near.getAttribute("aria-label")?.startsWith("Remove "), near.outerHTML);
});

test("removing this computer from a device says the connection ends", async (t) => {
  const host = new FakeHost();
  host.remote = { ...host.remote, local: false };
  const { root, text } = await open(t, host);
  const row = [...root.querySelectorAll("li")].find((li) => li.textContent?.includes("build-01"))!;
  await settled(() => button(row as HTMLElement, "Remove...").click());
  assert.ok(text().includes("this connection ends"), text());
  assert.ok(text().includes("Only someone at build-01 can turn remote access on again."), text());
  assert.ok(text().includes("Paired devices are kept."), text());
});

test("before remote access is on here, a join code is only entered; once on, Add another desktop makes one", async (t) => {
  const off = new FakeHost();
  off.remote = { ...off.remote, enabled: false, connected: false, local: true };
  const before = await open(t, off);
  await settled();
  assert.ok(before.text().includes("Join code from another desktop"), before.text());
  assert.ok(!before.text().includes("Add another desktop"), "no row to make a code that cannot be made yet");
  const on = await open(t);
  assert.ok(on.text().includes("Add another desktop"));
});

test("the relay field names the default relay, and Use the default relay puts it back through Change relay", async (t) => {
  const host = new FakeHost();
  host.remote = { ...host.remote, relay: "https://relay.example" };
  const { root, text } = await open(t, host);
  await settled();
  const field = [...root.querySelectorAll("label")].find((l) => l.textContent === "Relay")!;
  const input = document.getElementById(field.getAttribute("for")!) as HTMLInputElement;
  assert.equal(document.getElementById(input.getAttribute("aria-describedby")!)!.textContent, relayHint("https://remote.flockdeck.ai"));
  assert.match(relayHint("https://remote.flockdeck.ai"), / The default is https:\/\/remote\.flockdeck\.ai\.$/);
  await settled(() => button(root, "Use the default relay").click());
  assert.equal(input.value, "https://remote.flockdeck.ai");
  assert.ok(!text().includes("Use the default relay"), "once it is the default, there is nothing to go back to");
  await settled(() => button(root, "Change relay...").click());
  await settled(() => button(document.querySelector(".dialog") as HTMLElement, "Change relay").click());
  assert.deepEqual(called(host, "remote.set").map((c) => (c.params as { relay?: string }).relay), ["https://remote.flockdeck.ai"]);
});

test("a host before minor 21 names no default relay, and offers no way back to one", async (t) => {
  const host = new FakeHost();
  host.minor = 20;
  host.remote = { ...host.remote, relay: "https://relay.example" };
  const { text } = await open(t, host);
  await settled();
  assert.ok(text().includes(relayHint(undefined)));
  assert.ok(!text().includes("The default is") && !text().includes("Use the default relay"));
});

test("a join code comes with the command that uses it", async (t) => {
  const { host, root, text } = await open(t);
  await settled(() => button(root, "Create code").click());
  assert.equal(called(host, "remote.joinCode").length, 1);
  assert.ok(text().includes("FLOCKDECK_REMOTE_JOIN=ABCD-EFGH flockdeck remote enable"), text());
  assert.ok(text().includes("Expires at"), text());
  // A desktop cannot scan, so the code is there for a phone to carry, and says so.
  const qr = root.querySelector('svg[aria-label="QR code of the join code"]')!;
  assert.equal(qr.querySelector("path")!.getAttribute("d"), qrPath(host.qrOf("ABCD-EFGH")));
  assert.ok(text().includes("To carry the code to the other desktop, scan it with your phone."), text());
});

test("while remote access is on, Pair a device is the way to pair, and makes the pairing code here", async (t) => {
  const { host, root, text } = await open(t);
  const pair = () => [...root.querySelectorAll("button")].find((b) => b.textContent === "Pair a device");
  for (let i = 0; i < 20 && !pair(); i++) await settled();
  assert.ok(pair(), "Pair a device is on the Remote page");
  assert.ok(root.querySelector('svg[aria-label="QR code of the remote page"]') === null, "no code that only opens the page");
  assert.ok(text().includes("Paired devices open Flockdeck at https://app.flockdeck.ai."), text());
  await settled(() => pair()!.click());
  await settled(() => button(dialog(), "Make link").click());
  for (let i = 0; i < 20 && !document.querySelector('svg[aria-label="QR code of the pairing link"]'); i++) await settled();
  assert.equal(called(host, "devices.startPairing").length, 1);
  assert.ok(document.querySelector('svg[aria-label="QR code of the pairing link"]'), "the code that pairs");
  await settled(() => button(dialog(), "Close").click());
  // Off, there is nothing to pair with.
  await settled(() => root.querySelector<HTMLElement>('[role="switch"], input[type="checkbox"]')!.click());
  await settled(() => button(document.body, "Turn off").click());
  for (let i = 0; i < 20 && pair(); i++) await settled();
  assert.equal(pair(), undefined);
});

test("the account is read again when the window gets the focus back", async (t) => {
  const { host } = await open(t);
  const before = called(host, "remote.get").length;
  await settled(() => window.dispatchEvent(new window.Event("focus")));
  assert.equal(called(host, "remote.get").length, before + 1);
});

const dialog = () => document.querySelector(".dialog") as HTMLElement;

test("the account is deleted only once delete is typed, and the page says what goes", async (t) => {
  const host = new FakeHost();
  host.remote = { ...host.remote, account: { ...host.remote.account!, subscribed: false } };
  const { root, text } = await open(t, host);
  button(root, "Delete account").focus();
  await settled(() => button(root, "Delete account").click());
  assert.ok(text().includes("The relay account for j***@example.com is deleted, with its 2 desktops"), text());
  assert.ok(text().includes("Paired devices are kept."), text());
  assert.ok(isOff(button(dialog(), "Delete account")));
  const field = dialog().querySelector("input")!;
  field.value = "delete";
  await settled(() => field.dispatchEvent(new Event("input", { bubbles: true })));
  await settled(() => button(dialog(), "Delete account").click());
  assert.deepEqual(called(host, "remote.deleteAccount").map((c) => c.params), [{ confirm: "delete" }]);
  for (let i = 0; i < 20 && !text().includes("Turn remote access on to register"); i++) await settled();
  assert.ok(text().includes("Turn remote access on to register with the relay."), text());
  // Delete account went with the account; the focus is not left on the page.
  await settled();
  assert.ok(document.activeElement === root.querySelector("[role=switch]"), document.activeElement?.outerHTML);
});

test("a subscribed account cannot be deleted until the subscription is cancelled", async (t) => {
  const { host, root, text } = await open(t);
  const b = button(root, "Delete account");
  assert.ok(isOff(b) && b.title === "Cancel the subscription from Billing first", b.title);
  assert.ok(text().includes("Deleting the account does not cancel the subscription."), text());
  assert.equal(called(host, "remote.deleteAccount").length, 0);
});

test("a device cannot delete the account, and the button says where to", async (t) => {
  const host = new FakeHost();
  host.remote = { ...host.remote, local: false, account: { ...host.remote.account!, subscribed: false } };
  const { root } = await open(t, host);
  const b = button(root, "Delete account");
  assert.ok(isOff(b) && b.title === "Delete the account from a desktop on the account", b.title);
  assert.equal(called(host, "remote.deleteAccount").length, 0);
});

test("while the relay waits for the email, the steps say its page opens in the browser, with the link to it", async (t) => {
  const host = new FakeHost();
  host.remote = { ...host.remote, enabled: false, connected: false, verify: { url: "https://remote.example/auth/verify#fdv_x", matchCode: "ABCD-1234", expires: new Date(Date.now() + 600_000).toISOString() } };
  const { root, text } = await open(t, host);
  for (let i = 0; i < 50 && !root.querySelector(".verify-code"); i++) await settled();
  assert.match(text(), /Enter your email address on the relay's page\. Turning remote access on here opens it in your browser\./);
  assert.equal(root.querySelector<HTMLAnchorElement>("ol a")?.href, "https://remote.example/auth/verify#fdv_x");
  assert.equal(root.querySelector(".verify-code")?.textContent, "ABCD-1234");
});

test("with remote access off, Remote says to turn it on to use the phone, and that the join code and invite are for later", async (t) => {
  const host = new FakeHost();
  host.remote = { ...host.remote, enabled: false, connected: false, account: undefined };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Remote, {})));
  t.after(() => void view.unmount());
  for (let i = 0; i < 50 && !view.root.textContent!.includes("Off:"); i++) await settled();
  const text = view.root.textContent!;
  assert.ok(text.includes("Turn it on to use Flockdeck from your phone, then choose Pair a device."), text);
  assert.ok(text.includes("Leave both empty for a new account."));
});

test("turning remote access off says the devices disconnect but stay paired", async (t) => {
  const { root } = await open(t);
  await settled(() => root.querySelector<HTMLElement>("[role=switch]")!.click());
  assert.equal(dialog().querySelector("h2")?.textContent, "Turn remote access off?");
  assert.match(dialog().textContent!, /All remote devices disconnect\. They stay paired, and connect again once it is back on\./);
  await settled(() => button(dialog(), "Cancel").click());
});
