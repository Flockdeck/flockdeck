// Settings > Remote and account, drawn against the fake host: the desktops on
// the account, the join code, and a host too old to have either.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller, memoryStorage } from "../src/app/controller.ts";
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

test("a desktop is removed after a yes, and only it", async (t) => {
  const { host, root, text } = await open(t);
  assert.ok(text().includes("build-01"), text());
  assert.ok(text().includes("This computer"), text());
  const row = [...root.querySelectorAll("li")].find((li) => li.textContent?.includes("lab-02"))!;
  await settled(() => button(row as HTMLElement, "Remove").click());
  assert.ok(text().includes("The desktops and devices it added stay."), text());
  await settled(() => button(document.body as HTMLElement, "Cancel").click());
  assert.equal(called(host, "remote.removeDesktop").length, 0);

  await settled(() => button(row as HTMLElement, "Remove").click());
  await settled(() => button(document.querySelector(".dialog") as HTMLElement, "Remove").click());
  assert.deepEqual(called(host, "remote.removeDesktop").map((c) => c.params), [{ id: "lab" }]);
  assert.ok(!root.textContent?.includes("lab-02"), root.textContent ?? "");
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

test("a 1.0.3 host, which has no desktop methods, is asked to update", async (t) => {
  const host = new FakeHost();
  host.unknown = ["remote.desktops", "remote.removeDesktop", "remote.joinCode"];
  const { root, text } = await open(t, host);
  assert.ok(text().includes("Update Flockdeck on this computer"), text());
  assert.ok(![...root.querySelectorAll("button")].some((b) => b.textContent === "Remove"));
  await settled(() => button(root, "Create code").click());
  assert.ok(!text().includes("unknown method"), text());
});

test("the account is read again when the window gets the focus back", async (t) => {
  const { host } = await open(t);
  const before = called(host, "remote.get").length;
  await settled(() => window.dispatchEvent(new window.Event("focus")));
  assert.equal(called(host, "remote.get").length, before + 1);
});
