// What a working session redraws at scale: a lead with a team of 20 helpers
// among 61 sessions. A working session sends a session.changed at each tool
// it runs, about every second. Counts are of component renders.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Shell } from "../src/app/Shell.tsx";
import { mount, settled, until } from "./dom.ts";
import { measureAsync } from "./renders.ts";

test("a working lead's tools redraw neither its terminal and lines, nor the team's lines", { timeout: 120000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "lead", { state: "working", tool: "Read" });
  const helpers = Array.from({ length: 20 }, (_, i) => host.addSession(p.id, `helper ${i}`, { state: i % 3 ? "idle" : "working", parentId: lead.id, startedBy: "session" }));
  for (let i = 0; i < 40; i++) host.addSession(p.id, `other ${i}`, { state: "idle" });
  host.team = { helpers: helpers.map((x) => ({ sessionId: x.id, parentId: lead.id, name: x.name, state: x.state, finished: false, readByParent: false })), pending: [], perSession: 20, onComputer: 20 };
  for (const m of ["vcs.status", "vcs.repos"]) host.took.set(m, 300);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  app.showTool("team", false);
  app.openSession(lead.id);
  await until(() => view.root.querySelectorAll(".team-line").length === 21 && !!view.root.querySelector(".session-tab"));
  // The lines load their code late: drawn before the counting starts.
  await new Promise((r) => setTimeout(r, 500));
  await settled();
  let n = 0;
  const tools = async () => {
    for (let i = 0; i < 10; i++) {
      n++;
      Object.assign(lead, { tool: n % 2 ? "Edit" : "Bash", filesTouched: [...(lead.filesTouched ?? []), `f${n}.ts`] });
      host.emit("session.changed", { ...lead });
      await settled();
    }
  };
  const drawn = await measureAsync("10 tools of a working lead, its tab and Team open", tools);
  // Before, each tool drew its terminal and the five lines over it (25 renders
  // in the tab), and the 21 lines of Team (31 renders).
  assert.equal(drawn.get("SessionTab"), 10, "the tab's head shows the tool");
  for (const name of ["TerminalView", "Lazy", "LimitNotice", "StuckNotice", "HelpersLine", "FinishedLine", "QueuedLine", "TeamLine", "StateDot"]) {
    assert.ok(!drawn.has(name), `${name} drawn ${drawn.get(name)} times`);
  }
  // A helper's state shows in its line, and draws that line alone.
  const helper = helpers[1]!;
  const state = await measureAsync("a helper starting work", async () => {
    Object.assign(helper, { state: "working" });
    host.emit("session.changed", { ...helper });
    await settled();
  });
  assert.equal(state.get("TeamLine"), 1, "its own line");
  await until(() => view.root.querySelector(`.team-line[data-key="${helper.id}"] .dot-working`) !== null);
});
