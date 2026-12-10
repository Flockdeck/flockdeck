// Settings > Remote and account, drawn against the fake host: the desktops on
// the account and the join code.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Remote } from "../src/settings/Remote.tsx";
import { button, mount, settled, window } from "./dom.ts";

after(() => window.happyDOM.close());

async function open(t: { after(f: () => void): void }, host = new FakeHost()) {
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Remote, {})));
  t.after(() => void view.unmount());
  for (let i = 0; i < 50 && (!view.root.textContent?.includes("Desktops") || view.root.textContent.includes("Loading...")); i++) await settled();
  return { host, root: view.root, text: () => document.body.textContent ?? "" };
}

const called = (host: FakeHost, method: string) => host.calls.filter((c) => c.method === method);

test("the account shows what 1.0 has: no sign-on, pairing by email, browsers or relay pages", async (t) => {
  const { root, text } = await open(t);
  for (const gone of ["Single sign-on", "Pair by email", "browser", "Manage account", "Sign in", "Send invite", "Invite by email"]) {
    assert.ok(!text().includes(gone), `still shows ${gone}`);
  }
  assert.ok(text().includes("2 computers"), text());
  assert.equal(root.querySelectorAll("a[target=_blank]").length, 0);
});

test("a desktop is removed after a yes, and only it, and the focus goes on to the next row", async (t) => {
  const { host, root, text } = await open(t);
  assert.ok(text().includes("build-01"), text());
  assert.ok(text().includes("This computer"), text());
  const row = [...root.querySelectorAll("li")].find((li) => li.textContent?.includes("lab-02"))!;
  // Each row's Remove says which desktop it removes.
  assert.ok(button(row as HTMLElement, "Remove").getAttribute("aria-label") === "Remove lab-02");
  button(row as HTMLElement, "Remove").focus();
  await settled(() => button(row as HTMLElement, "Remove").click());
  assert.ok(text().includes("The desktops and devices it added stay."), text());
  await settled(() => button(document.body as HTMLElement, "Cancel").click());
  assert.equal(called(host, "remote.removeDesktop").length, 0);

  await settled(() => button(row as HTMLElement, "Remove").click());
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
  await settled(() => button(row as HTMLElement, "Remove").click());
  assert.ok(text().includes("this connection ends"), text());
  assert.ok(text().includes("Only someone at build-01 can turn remote access on again."), text());
  assert.ok(text().includes("Paired devices are kept."), text());
});

test("a join code comes with the command that uses it", async (t) => {
  const { host, root, text } = await open(t);
  await settled(() => button(root, "Create code").click());
  assert.equal(called(host, "remote.joinCode").length, 1);
  assert.ok(text().includes("FLOCKDECK_REMOTE_JOIN=ABCD-EFGH flockdeck remote enable"), text());
  assert.ok(text().includes("Expires at"), text());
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
  assert.ok(text().includes("The relay account for j***@example.com is deleted, with its 2 computers"), text());
  assert.ok(text().includes("Paired devices are kept."), text());
  assert.ok(button(dialog(), "Delete account").disabled);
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
  assert.ok(b.disabled && b.title === "Cancel the subscription from Billing first", b.title);
  assert.ok(text().includes("Deleting the account does not cancel the subscription."), text());
  assert.equal(called(host, "remote.deleteAccount").length, 0);
});

test("a device cannot delete the account, and the button says where to", async (t) => {
  const host = new FakeHost();
  host.remote = { ...host.remote, local: false, account: { ...host.remote.account!, subscribed: false } };
  const { root } = await open(t, host);
  const b = button(root, "Delete account");
  assert.ok(b.disabled && b.title === "Delete the account from a computer on the account", b.title);
  assert.equal(called(host, "remote.deleteAccount").length, 0);
});
