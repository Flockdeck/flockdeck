// A session the host has marked as maybe stuck, on the desk and the phone.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { cardLine } from "../src/phone/sessions/groups.ts";
import { StuckNotice } from "../src/sessions/StuckNotice.tsx";
import { dot, mayBeStuck, stateLine } from "../src/sessions/model.ts";
import type { Session } from "../../proto/ts/proto.ts";
import { button, mount, settled, until } from "./dom.ts";

const working = { id: "s1", name: "Session 1", state: "working", tool: "Bash", projectId: "p1", checkout: "/o", stateSince: "", background: 0 } as unknown as Session;
const stuck = { ...working, stuckSince: "2026-12-15T09:07:00Z" };

test("a session marked as maybe stuck says so on its row, desk and phone, with a dot that asks for the person", () => {
  assert.equal(stateLine(stuck), "may be stuck");
  assert.equal(dot(stuck), "waiting");
  assert.equal(cardLine(stuck, "orchard", [], false), "may be stuck");
  assert.equal(stateLine(working), "working: Bash");
  assert.equal(cardLine(working, "orchard", [], false), "Bash");
  // Only a working session is: a mark left on one whose turn ended means nothing.
  assert.equal(mayBeStuck({ ...stuck, state: "finished" }), false);
});

test("the notice of a session that may be stuck offers Restart and End, each asked about first", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => !!app.state.projectId);
  const view = await mount(h(App.Provider, { value: app }, h(StuckNotice, { session: stuck })));
  t.after(() => view.unmount());
  assert.match(view.root.textContent ?? "", /This session may be stuck/);
  await settled(() => button(view.root, "Restart").click());
  assert.equal(app.state.dialog?.kind === "confirm" && app.state.dialog.title, 'Restart "Session 1"?');
  await settled(() => button(view.root, "End session...").click());
  assert.equal(app.state.dialog?.kind === "confirm" && app.state.dialog.title, 'End "Session 1"?');

  const quiet = await mount(h(App.Provider, { value: app }, h(StuckNotice, { session: working })));
  t.after(() => quiet.unmount());
  assert.equal(quiet.root.textContent, "", "a session not marked shows nothing");
});
