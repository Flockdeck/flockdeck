// The state files the host could not read and moved aside: an Owner window
// shows each with what was lost and where it is kept until it is dismissed,
// and a Watch device is told nothing.
import { mount, settled, until, window, button } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Shell } from "../src/app/Shell.tsx";
import { PhoneShell } from "../src/phone/app/PhoneShell.tsx";

const kept = "/home/me/.config/flockdeck/sessions.json.damaged-20261215-101500.000";

function damagedHost() {
  const host = new FakeHost();
  host.addProject("orchard", "/o");
  host.stateNotices = [{ path: kept, message: "Your session list was damaged and has been reset." }];
  return host;
}

test("an Owner window names the damaged file and where it is kept, Show in folder shows it, and Dismiss puts it away for good", { timeout: 20000 }, async (t) => {
  const host = damagedHost();
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Your session list was damaged"));
  const banner = [...view.root.querySelectorAll<HTMLElement>(".banner")].find((b) => b.textContent!.includes("session list"))!;
  assert.match(banner.textContent!, /The old file is kept at \/home\/me\/\.config\/flockdeck\/sessions\.json\.damaged-/);
  await settled(() => button(banner, "Show in folder").click());
  assert.deepEqual(host.calls.filter((c) => c.method === "state.reveal").map((c) => c.params), [{ path: kept }]);
  await settled(() => button(banner, "Dismiss").click());
  await until(() => !view.root.textContent!.includes("Your session list was damaged"));
  assert.equal(host.stateNotices.length, 0);

  const again = deskController(createClient(host.connect), memoryStorage());
  t.after(() => again.dispose());
  await until(() => again.state.conn.status === "connected");
  await settled();
  assert.deepEqual(again.state.stateNotices, [], "a dismissed notice stays dismissed");
});

test("a Watch device asks nothing and shows nothing", { timeout: 20000 }, async (t) => {
  const host = damagedHost();
  host.role = "watch";
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  await settled();
  assert.deepEqual(app.state.stateNotices, []);
  assert.ok(!host.calls.some((c) => c.method.startsWith("state.")));
});

test("an Owner phone shows the notice too", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  t.after(() => window.happyDOM.setURL("http://localhost/"));
  const host = damagedHost();
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Your session list was damaged"));
});
