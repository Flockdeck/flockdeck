// The desktop's banner when the relay refuses it and it needs the person to
// sign in again.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { Offline } from "../src/devices/Offline.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { button, mount, settled, window } from "./dom.ts";

after(() => window.happyDOM.close());

test("a refused desktop asks to sign in again, and its button starts it in Settings", async (t) => {
  const host = new FakeHost();
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Offline, {})));
  t.after(() => view.unmount());
  await settled(() => host.emit("host.notice", { kind: "offline", message: "refused" }));
  const text = view.root.textContent ?? "";
  assert.match(text, /Sign in again/);
  assert.doesNotMatch(text, /off and on/);
  await settled(() => button(view.root, "Sign in again").click());
  await settled();
  assert.deepEqual(host.calls.filter((c) => c.method === "remote.set").map((c) => c.params), [{ enabled: true }]);
  assert.equal(app.state.settingsPage, "remote");
});
