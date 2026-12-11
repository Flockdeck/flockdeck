// What v1.0.11 added at the desk, on the phone and for each role, as the
// remote parity rule asks: the same actions behind the same gates.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { SessionBranch } from "../src/sessions/SessionTab.tsx";
import { mount, until } from "./dom.ts";

test("a watching device's branch summary offers neither the diff nor the merge, which are an owner's", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.role = "watch";
  const s = host.addSession(p.id, "Fixes", { checkout: "/work/orchard-wt/side" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.sessions);
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(SessionBranch, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".branch-summary"));
  const labels = [...view.root.querySelectorAll("button")].map((b) => b.textContent);
  assert.equal(labels.includes("Branch diff"), false);
  assert.equal(labels.includes("Merge..."), false);
});
