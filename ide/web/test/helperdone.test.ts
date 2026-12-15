// A helper that finishes is told, with Review for the branch it worked on,
// unless that is turned off; a finished turn of any other session is told
// only when asked for.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { Toast } from "../src/app/Overlays.tsx";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { button, mount, settled, until } from "./dom.ts";

async function team(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead", { state: "working" });
  const helper = host.addSession(p.id, "fix-flag", { state: "working", parentId: lead.id, checkout: "/o-fix" });
  const storage = memoryStorage();
  const app = deskController(createClient(host.connect), storage, 1400);
  t.after(() => app.dispose());
  let shown = 0;
  app.notifier = { permission: () => "granted", ask: async () => "granted", show: () => (shown++, true) };
  app.helperSettleMs = 0;
  await until(() => (app.state.sessions?.length ?? 0) === 2);
  return { host, app, lead, helper, storage, shown: () => shown };
}

test("a helper that finishes is told with Review, though finished turns are not asked for", { timeout: 20000 }, async (t) => {
  const { host, app, lead, helper } = await team(t);
  app.setNotify({ browser: true });
  assert.equal(app.state.notify.finished, false);
  assert.equal(app.state.notify.helpers, true);
  host.setSession(lead.id, { state: "idle" });
  await until(() => app.state.sessions!.find((s) => s.id === lead.id)!.state === "idle");
  assert.equal(app.state.toast, undefined, "the lead's turn is not told");
  host.setSession(helper.id, { state: "finished" });
  await until(() => app.state.toast !== undefined);
  assert.equal(app.state.toast!.text, "fix-flag has finished: review its branch to merge it or ask for changes");
  assert.equal(app.state.toast!.review, true);

  const view = await mount(h(App.Provider, { value: app }, h(Toast, { onOpen: (id: string) => app.openSession(id) })));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Review").click());
  await until(() => app.state.reviewCheckout === "/o-fix");
  assert.equal(app.state.toast, undefined);
});

test("helpers finishing can be left untold, and a helper in its parent's folder has nothing to review", { timeout: 20000 }, async (t) => {
  const { host, app, helper, storage } = await team(t);
  app.setNotify({ helpers: false });
  host.setSession(helper.id, { state: "finished" });
  await until(() => app.state.sessions!.find((s) => s.id === helper.id)!.state === "finished");
  assert.equal(app.state.toast, undefined);
  assert.equal(deskController(createClient(host.connect), storage).state.notify.helpers, false);

  app.setNotify({ helpers: true });
  host.setSession(helper.id, { state: "working", checkout: "" });
  host.setSession(helper.id, { state: "idle" });
  await until(() => app.state.toast !== undefined);
  assert.equal(app.state.toast!.text, "fix-flag has finished");
  assert.equal(app.state.toast!.review, undefined);
});

test("a Watch window is told a helper finished, without Review, which needs an Owner", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.role = "watch";
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead", { state: "idle" });
  const helper = host.addSession(p.id, "fix-flag", { state: "working", parentId: lead.id, checkout: "/o-fix" });
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  app.helperSettleMs = 0;
  await until(() => (app.state.sessions?.length ?? 0) === 2);
  host.setSession(helper.id, { state: "finished" });
  await until(() => app.state.toast !== undefined);
  assert.equal(app.state.toast!.text, "fix-flag has finished");
  assert.equal(app.state.toast!.review, undefined);
});

test("a helper told finished that goes back to work is taken out of the notice, and one still done stays in it", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead", { state: "idle" });
  const a = host.addSession(p.id, "api", { state: "working", parentId: lead.id });
  const b = host.addSession(p.id, "web", { state: "working", parentId: lead.id });
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  app.helperSettleMs = 0;
  await until(() => (app.state.sessions?.length ?? 0) === 3);
  host.setSession(a.id, { state: "finished" });
  host.setSession(b.id, { state: "finished" });
  await until(() => app.state.toast?.text === "2 sessions have finished: api and web");
  host.setSession(a.id, { state: "working" });
  await until(() => app.state.toast?.text === "web has finished");
  assert.equal(app.state.toast!.sessionId, b.id);
  host.setSession(b.id, { state: "working" });
  await until(() => app.state.toast === undefined);
});
