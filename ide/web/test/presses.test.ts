// A button pressed twice before its view draws again, as happens on a slow
// link: the second press must not send the action again.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { NewSession } from "../src/sessions/new/NewSession.tsx";
import { Start } from "../src/phone/start/Start.tsx";
import { deskController } from "./deskapp.ts";
import { slowLink } from "./latency.ts";
import { button, mount, settled, until } from "./dom.ts";

/**
 * A desk window on a host with one project, over a link of 100 ms each way.
 * The second press comes while the first one's answer is on its way, which it
 * is on any link slower than the window's next draw.
 */
async function slowDesk(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const link = slowLink(host.connect, 100);
  const transport = createClient(link.connect, { backoff: [0.1] });
  const app = deskController(transport, memoryStorage());
  t.after(() => (app.dispose(), transport.close()));
  await until(() => app.state.conn.status === "connected" && app.state.projectId === p.id && typeof app.state.status === "object", 15000);
  return { host, p, app };
}

const calls = (host: FakeHost, method: string) => host.calls.filter((c) => c.method === method).length;

test("a confirmation's action pressed twice runs once", { timeout: 30000 }, async (t) => {
  const { app } = await slowDesk(t);
  const view = await mount(h(App.Provider, { value: app }, h(Dialogs, {})));
  t.after(() => view.unmount());
  let runs = 0;
  await settled(() =>
    app.store.set({
      dialog: { kind: "confirm", title: "Merge fix into main?", text: "", action: "Merge", busy: "Merging...", run: () => (runs++, app.transport.call("vcs.status", { projectId: app.state.projectId!, checkout: "" }).then(() => {})) },
    }),
  );
  const merge = button(view.root, "Merge");
  // Both before the dialog draws Merging...
  merge.click();
  merge.click();
  await settled();
  assert.equal(runs, 1);
  await until(() => app.state.dialog === undefined, 15000);
  assert.equal(runs, 1);
});

test("Start session pressed twice on a slow link starts one session", { timeout: 30000 }, async (t) => {
  const { host, app } = await slowDesk(t);
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  await settled(() => {
    const text = view.root.querySelector("textarea")!;
    text.value = "Add a retry button";
    text.dispatchEvent(new Event("input", { bubbles: true }));
  });
  const start = button(view.root, "Start session");
  start.click();
  start.click();
  await until(() => calls(host, "sessions.start") > 0, 15000);
  await until(() => app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "session")), 15000);
  assert.equal(calls(host, "sessions.start"), 1);
});

test("the phone's Start pressed twice on a slow link starts one session", { timeout: 30000 }, async (t) => {
  const { host, app } = await slowDesk(t);
  let started = 0;
  const view = await mount(h(App.Provider, { value: app }, h(Start, { onStarted: () => void started++ })));
  t.after(() => view.unmount());
  await settled(() => {
    const text = view.root.querySelector("textarea")!;
    text.value = "Add a retry button";
    text.dispatchEvent(new Event("input", { bubbles: true }));
  });
  const start = button(view.root, "Start session");
  start.click();
  start.click();
  await until(() => started > 0, 15000);
  await settled();
  assert.equal(calls(host, "sessions.start"), 1);
  assert.equal(started, 1);
});

test("Team on a slow link says it is loading, not that there are no helpers, until the sessions are read", { timeout: 30000 }, async (t) => {
  const { TeamTab, noHelpersText } = await import("../src/team/TeamTab.tsx");
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  const link = slowLink(host.connect, 100);
  const transport = createClient(link.connect, { backoff: [0.1] });
  const app = deskController(transport, memoryStorage());
  t.after(() => (app.dispose(), transport.close()));
  const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => view.unmount());
  const text = () => view.root.textContent ?? "";
  await until(() => text().includes("Loading the team..."));
  assert.ok(!text().includes(noHelpersText));
  await until(() => app.state.sessions !== undefined, 15000);
  await settled();
  assert.ok(text().includes(noHelpersText) && !text().includes("Loading the team..."));
});
