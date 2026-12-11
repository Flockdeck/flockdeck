// Imported first: it gives the components below a DOM.
import { mount, settled, until, window } from "./dom.ts";
import { after, test } from "node:test";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { TeamTab } from "../src/team/TeamTab.tsx";
import assert from "node:assert/strict";
import type { Helper, Session, TeamState } from "../../proto/ts/proto.ts";
import type { Transport } from "../src/net/transport.ts";
import { nodeLine, tree } from "../src/team/model.ts";
import { followTeam } from "../src/team/state.ts";

after(() => window.happyDOM.close());

const session = (id: string, patch: Partial<Session> = {}) => ({ id, projectId: "p", name: id, state: "idle", ...patch }) as Session;
const helper = (sessionId: string, parentId: string, patch: Partial<Helper> = {}): Helper => ({ sessionId, parentId, name: sessionId, state: "working", finished: false, readByParent: false, ...patch });

test("the team tree follows who started whom", () => {
  const sessions = [session("lead"), session("a", { parentId: "lead" }), session("alone"), session("b", { parentId: "a" })];
  const helpers = [helper("a", "lead", { finished: true }), helper("b", "a"), helper("gone", "lead", { finished: true, readByParent: true })];
  const nodes = tree(sessions, helpers, "p");
  assert.deepEqual(nodes.map((n) => [n.id, n.depth]), [["lead", 0], ["a", 1], ["b", 2], ["gone", 1]]);
  assert.equal(nodeLine(nodes[0]!, "manager"), "manager, 1 result waiting to be read");
  assert.equal(nodeLine(nodes[3]!, undefined), "finished");
  assert.equal(nodes[3]!.open, false);
  assert.deepEqual(tree(sessions, helpers, "other"), []);
});

test("a team change that comes before the first read is answered is kept", async () => {
  let answer!: (t: TeamState) => void;
  let listener!: (t: TeamState) => void;
  const transport = {
    call: () => new Promise<TeamState>((r) => (answer = r)),
    on: (_: string, l: (t: TeamState) => void) => ((listener = l), () => {}),
  } as unknown as Transport;
  const seen: (TeamState | undefined)[] = [];
  followTeam(transport, (t) => seen.push(t));
  const asked = { helpers: [], pending: [{ id: "q1" }] } as unknown as TeamState;
  const answered = { helpers: [], pending: [] } as TeamState;
  // The ask was answered on another device while the read was on its way.
  listener(answered);
  answer(asked);
  await new Promise((r) => setTimeout(r, 0));
  assert.deepEqual(seen, [answered]);
});

test("Start a team says which setting to change when no role can start helpers", { timeout: 20000 }, async (t) => {
  const shown = async (maySpawn: boolean) => {
    const host = new FakeHost();
    host.addProject("orchard", "/o");
    host.roles = [{ id: "lead", name: "manager", maySpawn, briefing: "Splits the work." }];
    const app = new Controller(createClient(host.connect), memoryStorage());
    t.after(() => app.dispose());
    await until(() => !!app.state.projectId);
    const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
    t.after(() => view.unmount());
    // The roles are read, and listed under Roles.
    await until(() => view.root.querySelector("td") !== null);
    return view.root.textContent!;
  };
  assert.match(await shown(false), /tick "Can start helpers"/);
  assert.doesNotMatch(await shown(true), /tick "Can start helpers"/);
});

test("Start a team says nothing of roles until they are read", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o");
  host.roles = [{ id: "lead", name: "manager", maySpawn: true, briefing: "Splits the work." }];
  host.holding.add("team.roles.list");
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.projectId);
  const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => view.unmount());
  await settled();
  assert.doesNotMatch(view.root.textContent!, /No role can start helpers/);
  host.release();
  await until(() => view.root.querySelector("td") !== null);
  assert.doesNotMatch(view.root.textContent!, /No role can start helpers/);
});
