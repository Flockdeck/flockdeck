// Team across projects: with managers in several open projects, the Team
// window shows every project's team at once, each under its name with its
// counts, and a helper of another project opens once that project is.
import { button, mount, settled, until } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { Helper, Session } from "../../proto/ts/proto.ts";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { TeamTool } from "../src/team/TeamTab.tsx";
import { projectTeams } from "../src/team/model.ts";

const helper = (s: Pick<Session, "id" | "name">, parentId: string): Helper => ({ sessionId: s.id, parentId, name: s.name, state: "working", finished: false, readByParent: true });

test("each open project with a team is listed with its own team, in the projects' order, and one without is not", () => {
  const s = (id: string, projectId: string, parentId?: string) => ({ id, name: id, projectId, parentId, state: "working", checkout: "/o", stateSince: "", background: 0, filesTouched: [] }) as unknown as Session;
  const sessions = [s("lead", "o"), s("h1", "o", "lead"), s("boss", "p"), s("h2", "p", "boss"), s("solo", "q")];
  const helpers = [helper(sessions[1]!, "lead"), helper(sessions[3]!, "boss")];
  const teams = projectTeams(sessions, helpers, [{ id: "p" }, { id: "q" }, { id: "o" }]);
  assert.deepEqual(
    teams.map((t) => [t.project.id, t.nodes.map((n) => n.id)]),
    [
      ["p", ["boss", "h2"]],
      ["o", ["lead", "h1"]],
    ],
  );
});

test("Team shows every project's team once another has one, each under its name and counts, and opens another's helper in its project", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const o = host.addProject("orchard", "/o");
  const p = host.addProject("plum", "/p");
  const lead = host.addSession(o.id, "Lead", { state: "working" });
  const h1 = host.addSession(o.id, "h1", { state: "working", parentId: lead.id });
  const boss = host.addSession(p.id, "Boss", { state: "working" });
  const h2 = host.addSession(p.id, "h2", { state: "working", parentId: boss.id });
  const h3 = host.addSession(p.id, "h3", { state: "waiting", parentId: boss.id });
  // An ended helper has no session: the host keeps it.
  const gone: Helper = { ...helper({ id: "gone", name: "gone" }, boss.id), state: "exited", finished: true };
  host.team = { helpers: [helper(h1, lead.id), helper(h2, boss.id), helper(h3, boss.id), gone], pending: [] };
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 5 && (app.state.projects?.length ?? 0) === 2);
  await settled(() => app.switchProject(o.id));
  const view = await mount(h(App.Provider, { value: app }, h(TeamTool, {})));
  t.after(() => view.unmount());
  const lines = () => [...view.root.querySelectorAll(".team-line")].map((b) => b.textContent);
  await until(() => lines().length === 2);
  assert.deepEqual(lines(), ["Lead", "h1"], "this project's team first");

  await settled(() => button(view.root, "All projects 2").click());
  await until(() => lines().length === 6);
  assert.deepEqual(lines(), ["Lead", "h1", "Boss", "h2", "h3", "gone"]);
  const heads = [...view.root.querySelectorAll(".team-project")].map((x) => [x.querySelector("h3")!.textContent, x.querySelector(".muted")!.textContent]);
  assert.deepEqual(heads, [
    ["orchard", "1 helper: 1 working"],
    ["plum", "3 helpers: 1 waiting, 1 working, 1 finished"],
  ]);
  assert.ok(!view.root.querySelector('.team-project [aria-label="Switch to orchard"]'), "the open project needs no switch");

  // Another project's ended helper is shown in that project's Team.
  await settled(() => button(view.root, "gone").click());
  await until(() => app.state.projectId === p.id && app.activeTab()?.kind === "team");
  assert.equal(app.state.teamPick, "gone");
});

test("Team offers no other projects while only the open one has a team", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const o = host.addProject("orchard", "/o");
  const p = host.addProject("plum", "/p");
  const lead = host.addSession(o.id, "Lead", { state: "working" });
  const h1 = host.addSession(o.id, "h1", { state: "working", parentId: lead.id });
  host.addSession(p.id, "Solo", { state: "working" });
  host.team = { helpers: [helper(h1, lead.id)], pending: [] };
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 3 && (app.state.projects?.length ?? 0) === 2);
  await settled(() => app.switchProject(o.id));
  const view = await mount(h(App.Provider, { value: app }, h(TeamTool, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".team-line").length === 2);
  assert.ok(!view.root.textContent!.includes("All projects"));
});
