// Imported first: it gives the components below a DOM.
import { button, isOff, mount, settled, until, window } from "./dom.ts";
import { test } from "node:test";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { Team as PhoneTeam } from "../src/phone/team/Team.tsx";
import { briefingHint, spawnHint } from "../src/team/roles/Roles.tsx";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { TeamTab, TeamTool, readAnswersPrompt } from "../src/team/TeamTab.tsx";
import { SpawnAsk } from "../src/team/SpawnQuestion.tsx";
import assert from "node:assert/strict";
import type { Helper, Session, TeamState } from "../../proto/ts/proto.ts";
import type { Transport } from "../src/net/transport.ts";
import { closedParentName, finishedBranches, nextFinished, nodeLine, teamSummary, tree, worktreeName, type Node } from "../src/team/model.ts";
import { followTeam } from "../src/team/state.ts";

const session = (id: string, patch: Partial<Session> = {}) => ({ id, projectId: "p", name: id, state: "idle", ...patch }) as Session;
const helper = (sessionId: string, parentId: string, patch: Partial<Helper> = {}): Helper => ({ sessionId, parentId, name: sessionId, state: "working", finished: false, readByParent: false, ...patch });

test("a helper in a worktree set has a Review for each repository's worktree, and the ask names them", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead");
  const login = host.addSession(p.id, "login", { parentId: lead.id, checkout: "/o-login", state: "working" });
  host.team = {
    helpers: [helper(login.id, lead.id, { name: "login", worktrees: ["/o-login/api", "/o-login/libs/shared"] })],
    pending: [{ id: "q", parentId: lead.id, parent: "Lead", projectId: p.id, task: "log in", worktree: "login", repos: ["api", "web"], role: "worker", mode: "acceptEdits" }],
  };
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 2);
  const view = await mount(h(App.Provider, { value: app }, h("div", {}, h(TeamTab, {}), h(SpawnAsk, {}))));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".team-node").length === 2);
  // The question's code loads the first time one comes.
  await until(() => /new, login of api, web/.test(view.root.textContent!));
  // The mode by the name New session gives it.
  assert.ok(view.root.textContent!.includes("Permission modeAccept edits (acceptEdits)"), view.root.textContent!);
  const node = [...view.root.querySelectorAll<HTMLButtonElement>(".team-node")].find((b) => b.querySelector("b")?.textContent === "login")!;
  await settled(() => node.click());
  const buttons = [...view.root.querySelectorAll("button")].map((b) => b.textContent);
  assert.ok(!buttons.includes("Review branch"), "the set's folder is no branch to review");
  assert.ok(buttons.includes("Review api") && buttons.includes("Review libs/shared"), buttons.join(" | "));
  const shared = [...view.root.querySelectorAll("button")].find((b) => b.textContent === "Review libs/shared")!;
  await settled(() => shared.click());
  assert.equal(app.state.reviewCheckout, "/o-login/libs/shared");
});

test("a set's worktree is named by its repository's path, with either separator", () => {
  assert.equal(worktreeName("/o-login", "/o-login/libs/shared"), "libs/shared");
  assert.equal(worktreeName("C:\\o-login", "C:\\o-login\\libs\\shared"), "libs/shared");
});

test("the team tree follows who started whom", () => {
  const sessions = [session("lead"), session("a", { parentId: "lead" }), session("alone"), session("b", { parentId: "a", state: "working", tool: "Edit", filesTouched: ["x.go", "y.go", "z.go"], checkout: "/w/b" })];
  const helpers = [helper("a", "lead", { finished: true }), helper("b", "a"), helper("gone", "lead", { finished: true, readByParent: true })];
  const nodes = tree(sessions, helpers, "p");
  assert.deepEqual(nodes.map((n) => [n.id, n.depth]), [["lead", 0], ["a", 1], ["b", 2], ["gone", 1]]);
  assert.equal(nodeLine(nodes[0]!, "manager"), "manager, 1 result waiting to be read");
  assert.equal(nodeLine(nodes[3]!, undefined), "finished");
  // What a helper is doing, and how much it has touched, at a glance.
  assert.equal(nodeLine(nodes[2]!, "worker"), "worker, working: Edit, 3 files edited");
  assert.equal(nodes[2]!.checkout, "/w/b");
  assert.equal(nodes[3]!.open, false);
  assert.deepEqual(tree(sessions, helpers, "other"), []);
  // A helper that ended with no answer stopped, or failed: it does not read as finished.
  const quit = tree([session("lead")], [helper("quit", "lead", { state: "exited" })], "p");
  assert.equal(nodeLine(quit[1]!, "worker"), "worker, stopped without an answer");
});

test("a session that is not working says which of its helpers it is waiting on", () => {
  const sessions = [
    session("lead", { state: "idle" }),
    session("api", { parentId: "lead", state: "working" }),
    session("web", { parentId: "lead", state: "waiting" }),
    session("docs", { parentId: "lead", state: "idle" }),
  ];
  const helpers = [helper("api", "lead"), helper("web", "lead"), helper("docs", "lead", { finished: true, readByParent: true }), helper("old", "lead", { state: "exited" })];
  const nodes = tree(sessions, helpers, "p");
  assert.deepEqual(nodes[0]!.waitingOn, ["api", "web"], "not one that answered or ended");
  assert.match(nodeLine(nodes[0]!, "manager"), /^manager, idle.*, waiting on api and web$/);
  // Working itself, it is not blocked.
  const busy = tree([{ ...sessions[0]!, state: "working" }, ...sessions.slice(1)], helpers, "p");
  assert.doesNotMatch(nodeLine(busy[0]!, "manager"), /waiting on/);
});

test("an ended manager waits on nobody: its helpers work on, and their answers are kept for it", () => {
  const sessions = [session("lead", { state: "exited" }), session("api", { parentId: "lead", state: "working" })];
  const nodes = tree(sessions, [helper("api", "lead")], "p");
  assert.equal(nodeLine(nodes[0]!, "manager"), "manager, exited, api still at work, its answer kept for when it is resumed");
});

test("several helpers waiting are each answered in Team, in any order; each answer has the way to its helper's branch", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead");
  const login = host.addSession(p.id, "login", { parentId: lead.id, checkout: "/o-login", state: "idle" });
  const ask = (id: string, task: string) => ({ id, parentId: lead.id, parent: "Lead", projectId: p.id, task, role: "worker" });
  host.team = { helpers: [helper(login.id, lead.id, { name: "login", finished: true })], pending: [ask("q1", "write docs"), ask("q2", "fix tests")] };
  host.results.set(lead.id, [{ sessionId: login.id, finalMessage: "Done", branch: "login", commits: ["c1"], files: ["a.go"], finishedAt: "2026-12-12T10:00:00Z", readByParent: false }]);
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 2);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".team-ask").length === 2);
  const second = view.root.querySelectorAll(".team-ask")[1]!;
  assert.match(second.textContent!, /fix tests/);
  await settled(() => second.querySelector<HTMLButtonElement>("button[aria-label='Refuse helper for Lead']")!.click());
  const asked = host.calls.filter((c) => c.method === "team.approveSpawn").map((c) => c.params);
  assert.deepEqual(asked, [{ id: "q2", allow: false }]);
  await until(() => view.root.querySelectorAll(".team-ask").length === 1);

  // The answer under the manager reviews the helper's branch.
  await until(() => !!view.root.querySelector(".team-result button[aria-label='Review branch of login']"));
  await settled(() => view.root.querySelector<HTMLButtonElement>(".team-result button[aria-label='Review branch of login']")!.click());
  assert.equal(app.state.reviewCheckout, "/o-login");

  // A node's menu is its session's.
  const node = [...view.root.querySelectorAll(".team-node")].find((b) => b.textContent!.startsWith("login"))!;
  await settled(() => node.dispatchEvent(new window.MouseEvent("contextmenu", { bubbles: true, cancelable: true }) as unknown as Event));
  assert.ok([...view.root.querySelectorAll("[role=menuitem]")].some((m) => m.textContent?.startsWith("Review its branch")));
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
    const app = deskController(createClient(host.connect), memoryStorage());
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

test("a role's dialog says what starting helpers and the briefing do", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.projectId);
  const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelector("td") !== null);
  await settled(() => [...view.root.querySelectorAll("button")].find((b) => b.textContent === "Edit")!.click());
  const dialog = view.root.querySelector('[role="dialog"]')!;
  assert.ok(dialog.textContent!.includes(spawnHint), "Can start helpers is said");
  const briefing = dialog.querySelector("textarea")!;
  const described = document.getElementById(briefing.getAttribute("aria-describedby") ?? "");
  assert.equal(described?.textContent, briefingHint, "the briefing's hint is read with the field");
});

test("Start a team says nothing of roles until they are read", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o");
  host.roles = [{ id: "lead", name: "manager", maySpawn: true, briefing: "Splits the work." }];
  host.holding.add("team.roles.list");
  const app = deskController(createClient(host.connect), memoryStorage());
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

test("a helper with a worktree of its own has Review branch beside Open session", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead");
  const fix = host.addSession(p.id, "fix-flag", { parentId: lead.id, checkout: "/w/fix", state: "working", tool: "Bash", filesTouched: ["a.go"] });
  host.team = { helpers: [helper(fix.id, lead.id, { name: "fix-flag" })], pending: [] };
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 2);
  const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("working: Bash, 1 file edited"));
  const node = [...view.root.querySelectorAll<HTMLButtonElement>(".team-node")].find((b) => b.querySelector("b")?.textContent === "fix-flag")!;
  await settled(() => node.click());
  const review = [...view.root.querySelectorAll("button")].find((b) => b.textContent === "Review branch")!;
  await settled(() => review.click());
  assert.equal(app.state.reviewCheckout, "/w/fix");
});

test("a helper's ask says how many more wait, and where asking is turned off", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead");
  const ask = (id: string) => ({ id, parentId: lead.id, parent: "Lead", projectId: p.id, task: `task ${id}`, worktree: "", role: "worker" });
  host.team = { helpers: [], pending: [ask("q1"), ask("q2"), ask("q3")] };
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(SpawnAsk, {})));
  t.after(() => view.unmount());
  await until(() => /task q1/.test(view.root.textContent!));
  assert.match(view.root.textContent!, /2 more helpers wait for an answer after this one\./);
  assert.match(view.root.textContent!, /turn off Ask before a session starts a helper in Settings > This project/);
});

/** A project with Lead and two helper sessions, and what the window shows of it. */
async function teamDesk(t: { after(f: () => unknown): void }, team: (lead: string, a: string, b: string) => TeamState) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead");
  const a = host.addSession(p.id, "login", { parentId: lead.id, checkout: "/o-login", state: "idle" });
  const b = host.addSession(p.id, "docs", { parentId: lead.id, checkout: "/o-docs", state: "idle" });
  host.team = team(lead.id, a.id, b.id);
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 3);
  await settled(() => app.switchProject(p.id));
  return { host, app, lead: lead.id, a: a.id, b: b.id, p };
}

const ask = (id: string, parentId: string, task: string) => ({ id, parentId, parent: "Lead", projectId: "p", task, role: "worker" });

test("Esc and Later leave a helper waiting in Team; only Start and Refuse answer it", { timeout: 20000 }, async (t) => {
  const { host, app, lead } = await teamDesk(t, (lead) => ({ helpers: [], pending: [ask("q1", lead, "write docs"), ask("q2", lead, "fix tests")] }));
  const view = await mount(h(App.Provider, { value: app }, h("div", {}, h(TeamTab, {}), h(SpawnAsk, {}))));
  t.after(() => view.unmount());
  const dialog = () => view.root.querySelector<HTMLElement>("[role=dialog]");
  await until(() => !!dialog());
  assert.match(dialog()!.textContent!, /write docs/);
  assert.equal(document.activeElement?.textContent, "Later", "typing meant for a terminal answers nothing");
  await settled(() => dialog()!.dispatchEvent(new window.KeyboardEvent("keydown", { key: "Escape", bubbles: true }) as unknown as Event));
  await until(() => dialog()?.textContent?.includes("fix tests") ?? false);
  const later = [...dialog()!.querySelectorAll("button")].find((b) => b.textContent === "Later")!;
  await settled(() => later.click());
  await until(() => !dialog());
  assert.deepEqual(host.calls.filter((c) => c.method === "team.approveSpawn"), [], "nothing was refused");
  assert.equal(view.root.querySelectorAll(".team-ask").length, 2, "both still wait in Team");
  assert.ok(lead);
});

test("Start all and Refuse all answer every helper waiting, after one confirmation", { timeout: 20000 }, async (t) => {
  const { host, app } = await teamDesk(t, (lead) => ({ helpers: [], pending: [ask("q1", lead, "write docs"), ask("q2", lead, "fix tests")] }));
  const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".team-ask").length === 2);
  const all = [...view.root.querySelectorAll("button")].find((b) => b.textContent === "Start all 2...")!;
  await settled(() => all.click());
  const d = app.state.dialog;
  assert.ok(d?.kind === "confirm" && d.action === "Start all");
  assert.deepEqual(d.facts, [["Lead", "write docs"], ["Lead", "fix tests"]]);
  assert.deepEqual(host.calls.filter((c) => c.method === "team.approveSpawn"), [], "asked first");
  await d.run();
  assert.deepEqual(host.calls.filter((c) => c.method === "team.approveSpawn").map((c) => c.params), [{ id: "q1", allow: true }, { id: "q2", allow: true }]);
});

test("every view of the team shares one read of it", { timeout: 20000 }, async (t) => {
  const { host, app, lead, a } = await teamDesk(t, (lead, a) => ({ helpers: [helper(a, lead, { finished: true })], pending: [] }));
  host.results.set(lead, [{ sessionId: a, finalMessage: "Done", branch: "login", commits: [], files: [], finishedAt: "2026-12-12T10:00:00Z", readByParent: true }]);
  const view = await mount(h(App.Provider, { value: app }, h("div", {}, h(TeamTab, {}), h(TeamTool, {}), h(SpawnAsk, {}))));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".team-result"));
  assert.equal(host.calls.filter((c) => c.method === "team.tree").length, 1);
});

test("Send to the manager now queues the prompt that hands it its helpers' answers", { timeout: 20000 }, async (t) => {
  const { host, app, lead, a } = await teamDesk(t, (lead, a) => ({ helpers: [helper(a, lead, { finished: true })], pending: [] }));
  host.results.set(lead, [{ sessionId: a, finalMessage: "Done", branch: "login", commits: [], files: [], finishedAt: "2026-12-12T10:00:00Z", readByParent: false }]);
  const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => view.unmount());
  const send = () => [...view.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === "Send to Lead now");
  await until(() => !!send());
  await settled(() => send()!.click());
  await until(() => host.calls.some((c) => c.method === "sessions.queue"));
  assert.deepEqual(host.calls.find((c) => c.method === "sessions.queue")!.params, { id: lead, text: readAnswersPrompt, was: "" });
  // Queued, the next prompt brings the answers already.
  await until(() => send()?.getAttribute("aria-disabled") === "true");
  assert.equal(send()!.title, "Lead has a prompt queued, and gets the answers with it");
});

test("Next finished reviews the finished helpers' branches one after another", { timeout: 20000 }, async (t) => {
  const node = (id: string, patch: Partial<Node>): Node => ({ id, name: id, state: "idle", depth: 1, unread: 0, finished: true, open: true, files: 0, checkout: `/w/${id}`, worktrees: [], waitingOn: [], running: 0, holding: [], places: "", ...patch });
  const list = finishedBranches([node("lead", { depth: 0 }), node("a", {}), node("busy", { finished: false }), node("set", { checkout: "/w/set", worktrees: ["/w/set/api", "/w/set/web"] }), node("shared", { checkout: "" })]);
  assert.deepEqual(list.map((b) => b.label), ["a", "set, api", "set, web"]);
  assert.equal(nextFinished(list, "")!.checkout, "/w/a");
  assert.equal(nextFinished(list, "/w/set/web")!.checkout, "/w/a", "around from the last");

  const { app, lead, a, b } = await teamDesk(t, (lead, a, b) => ({ helpers: [helper(a, lead, { finished: true }), helper(b, lead, { finished: true })], pending: [] }));
  const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => view.unmount());
  const next = () => [...view.root.querySelectorAll<HTMLButtonElement>(".team-next button")][0]!;
  await until(() => !!view.root.querySelector(".team-next"));
  assert.match(view.root.querySelector(".team-next")!.textContent!, /2 finished branches to review/);
  await settled(() => next().click());
  assert.equal(app.state.reviewCheckout, "/o-login");
  assert.match(view.root.querySelector(".team-next")!.textContent!, /Reviewing 1 of 2 finished: login/);
  await settled(() => next().click());
  assert.equal(app.state.reviewCheckout, "/o-docs");
  assert.ok(lead && a && b);
});

test("helpers of a manager closed while they work stay under it, counted, with its results still to be read", () => {
  const sessions = [session("api", { parentId: "lead", state: "working" })];
  const helpers = [helper("api", "lead"), helper("web", "lead", { finished: true })];
  const nodes = tree(sessions, helpers, "p");
  assert.deepEqual(nodes.map((n) => [n.id, n.name, n.depth]), [["lead", closedParentName, 0], ["api", "api", 1]]);
  assert.equal(nodes[0]!.open, false, "there is no session to open");
  assert.equal(teamSummary(nodes), "1 helper: 1 working");
  // One that has worked on one step for long enough is said to be maybe stuck, not working.
  const stuckAt = tree([session("api", { parentId: "lead", state: "working", stuckSince: "2026-12-17T09:00:00Z" })], helpers, "p");
  assert.equal(teamSummary(stuckAt), "1 helper: 1 may be stuck");
  // A helper of another project, or of a session closed with all its helpers ended, is not shown.
  assert.deepEqual(tree([], helpers, "p"), []);
});

test("a helper is written to from Team without opening its session, and an ended one offers no box", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead");
  const api = host.addSession(p.id, "api", { parentId: lead.id, checkout: "/w/api", state: "working" });
  host.team = { helpers: [helper(api.id, lead.id, { name: "api" }), helper("gone", lead.id, { name: "gone", state: "exited", finished: true })], pending: [] };
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 2);
  const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => view.unmount());
  const pick = (name: string) => settled(() => [...view.root.querySelectorAll<HTMLButtonElement>(".team-node")].find((b) => b.querySelector("b")?.textContent === name)!.click());
  await until(() => view.root.querySelectorAll(".team-node").length === 3);
  await pick("api");
  const box = view.root.querySelector<HTMLTextAreaElement>(".team-message textarea")!;
  assert.ok(isOff(button(view.root, "Send")), "nothing to send yet");
  box.value = "Use the v2 client.";
  await settled(() => box.dispatchEvent(new Event("input", { bubbles: true })));
  await settled(() => button(view.root, "Send").click());
  await until(() => host.calls.some((c) => c.method === "sessions.queue"));
  assert.deepEqual(host.calls.find((c) => c.method === "sessions.queue")!.params, { id: api.id, text: "Use the v2 client.", was: "" });
  assert.equal(app.activeTab(), undefined, "no session was opened");
  await pick("gone");
  assert.ok(view.root.querySelector(".team-message") === null);
});

test("on the phone a helper's row opens to a message box and End session, and a Watch device has neither", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead");
  const api = host.addSession(p.id, "api", { parentId: lead.id, checkout: "/w/api", state: "working" });
  host.team = { helpers: [helper(api.id, lead.id, { name: "api" })], pending: [] };
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 2);
  const view = await mount(h(App.Provider, { value: app }, h(PhoneTeam, { onOpen: () => {}, onBranch: () => {}, onReview: () => {}, onBack: () => {} })));
  t.after(() => view.unmount());
  await until(() => /waiting on api/.test(view.root.textContent!));
  await settled(() => [...view.root.querySelectorAll<HTMLButtonElement>(".phone-row")].find((b) => b.querySelector("b")?.textContent === "api")!.click());
  const box = view.root.querySelector<HTMLTextAreaElement>(".team-message textarea")!;
  box.value = "Stop at the tests.";
  await settled(() => box.dispatchEvent(new Event("input", { bubbles: true })));
  await settled(() => button(view.root, "Send").click());
  await until(() => host.calls.some((c) => c.method === "sessions.queue" && c.params.id === api.id));
  await settled(() => button(view.root, "End session...").click());
  assert.equal(app.state.dialog?.kind === "confirm" && app.state.dialog.title, 'End "api"?');
});

test("a Watch device's phone team has no message box and no End", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.role = "watch";
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead");
  const api = host.addSession(p.id, "api", { parentId: lead.id, state: "working" });
  host.team = { helpers: [helper(api.id, lead.id, { name: "api" })], pending: [] };
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 2);
  const view = await mount(h(App.Provider, { value: app }, h(PhoneTeam, { onOpen: () => {}, onBranch: () => {}, onReview: () => {}, onBack: () => {} })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".phone-row").length === 2);
  await settled(() => [...view.root.querySelectorAll<HTMLButtonElement>(".phone-row")].find((b) => b.querySelector("b")?.textContent === "api")!.click());
  assert.ok(view.root.querySelector(".team-message") === null);
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "End session..."));
});

test("on the phone a screen reader hears who started each helper, which the eye reads from the indent", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead");
  const api = host.addSession(p.id, "api", { parentId: lead.id, state: "working" });
  host.team = { helpers: [helper(api.id, lead.id, { name: "api" })], pending: [] };
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 2);
  const view = await mount(h(App.Provider, { value: app }, h(PhoneTeam, { onOpen: () => {}, onBranch: () => {}, onReview: () => {}, onBack: () => {} })));
  t.after(() => view.unmount());
  const row = (name: string) => [...view.root.querySelectorAll<HTMLButtonElement>(".phone-row")].find((b) => b.querySelector("b")?.textContent === name);
  await until(() => !!row("api"));
  assert.equal(row("api")!.querySelector(".sr")?.textContent, "started by Lead");
  assert.ok(row("Lead")!.querySelector(".sr") === null, "the session at the top was started by no one");
});

test("a session at its limit of helpers says which finished ones to end to start another", () => {
  const four = ["a", "b", "c", "d"];
  const sessions = [session("lead", { state: "idle" }), ...four.map((id) => session(id, { parentId: "lead", state: id === "a" || id === "c" ? "idle" : "working" }))];
  const helpers = four.map((id) => helper(id, "lead", { finished: id === "a" || id === "c", readByParent: true }));
  const nodes = tree(sessions, helpers, "p");
  assert.equal(nodes[0]!.running, 4);
  assert.match(nodeLine(nodes[0]!, "manager"), /, 4 of 4 helpers running, the most at once: end a and c, finished, to start another$/);
  // None answered: ending one is the only way.
  const busy = tree(sessions, four.map((id) => helper(id, "lead")), "p");
  assert.match(nodeLine(busy[0]!, "manager"), /4 of 4 helpers running, the most at once: another starts when one is ended$/);
  // One ended frees its place, and the line says nothing of places.
  const three = tree([...sessions.slice(0, 4), session("d", { parentId: "lead", state: "exited" })], helpers, "p");
  assert.equal(three[0]!.running, 3);
  assert.doesNotMatch(nodeLine(three[0]!, "manager"), /helpers running/);
  // A helper's cost is in its line, from usage.
  assert.equal(nodeLine(nodes[2]!, "worker", "~$1.20"), "worker, working, ~$1.20");
});

for (const where of ["desk", "phone"] as const) {
  test(`on the ${where} a lead at its limit names the finished helpers to end, ends them in one, and each helper says what it cost`, { timeout: 20000 }, async (t) => {
    const host = new FakeHost();
    const p = host.addProject("orchard", "/o");
    const lead = host.addSession(p.id, "Lead");
    const four = ["api", "web", "docs", "tests"].map((name, i) => host.addSession(p.id, name, { parentId: lead.id, checkout: `/o-${name}`, state: i < 2 ? "idle" : "working" }));
    host.team = { helpers: four.map((s, i) => ({ sessionId: s.id, parentId: lead.id, name: s.name, state: i < 2 ? "finished" : "working", finished: i < 2, readByParent: true })), pending: [] };
    host.usage = { statusLine: true, windows: [], sessions: [{ id: four[2]!.id, costUsd: 1.2 }] };
    const app = deskController(createClient(host.connect), memoryStorage(), where === "desk" ? 1400 : 390);
    t.after(() => app.dispose());
    await until(() => (app.state.sessions?.length ?? 0) === 5);
    const view = await mount(h(App.Provider, { value: app }, where === "desk" ? h(TeamTab, {}) : h(PhoneTeam, { onOpen: () => {}, onBranch: () => {}, onReview: () => {}, onBack: () => {} })));
    t.after(() => view.unmount());
    await until(() => /4 of 4 helpers running, the most at once: end api and web, finished, to start another/.test(view.root.textContent!));
    assert.match(view.root.textContent!, /docs[^]*working, ~\$1\.20/);
    const row = [...view.root.querySelectorAll<HTMLButtonElement>(where === "desk" ? ".team-node" : ".phone-row")].find((b) => b.querySelector("b")?.textContent?.startsWith("Lead"))!;
    await settled(() => row.click());
    await settled(() => button(view.root, "End 2 finished helpers").click());
    const dialog = app.state.dialog;
    assert.ok(dialog?.kind === "confirm" && dialog.title === "End 2 finished helpers?");
    await dialog.run();
    await until(() => host.sessions.length === 3);
    assert.deepEqual(host.sessions.map((x) => x.name), ["Lead", "docs", "tests"], "those at work are left alone");
  });
}

test("on the desk a helper still running has End in Team, which frees its place", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead");
  const api = host.addSession(p.id, "api", { parentId: lead.id, state: "idle" });
  host.team = { helpers: [{ sessionId: api.id, parentId: lead.id, name: "api", state: "finished", finished: true, readByParent: true }], pending: [] };
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 2);
  const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".team-node").length === 2);
  const node = [...view.root.querySelectorAll<HTMLButtonElement>(".team-node")].find((b) => b.querySelector("b")?.textContent === "api")!;
  await settled(() => node.click());
  const end = [...view.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.getAttribute("aria-label") === "End api" || b.textContent === "End session...")!;
  assert.ok(end, "End is in Team, not only in the menu");
  await settled(() => end.click());
  assert.equal(app.state.dialog?.kind === "confirm" && app.state.dialog.title, 'End "api"?');
});

test("the limits are the host's, and the computer's is said only when it is the one that binds", () => {
  const two = [session("lead"), session("a", { parentId: "lead", state: "working" }), session("b", { parentId: "lead", state: "working" })];
  const helpers2 = [helper("a", "lead"), helper("b", "lead")];
  assert.match(nodeLine(tree(two, helpers2, "p", { perSession: 2, onComputer: 8 })[0]!, "manager"), /2 of 2 helpers running, the most at once/);
  assert.doesNotMatch(nodeLine(tree(two, helpers2, "p")[0]!, "manager"), /helpers running/, "an older host's 4");
  // Eight helpers on the computer, three of them this lead's, five another project's.
  const others = Array.from({ length: 5 }, (_, i) => ({ ...session(`o${i}`, { parentId: "far", state: "working" }), projectId: "q" }));
  const mine = [session("lead"), ...["a", "b", "c"].map((id) => session(id, { parentId: "lead", state: "working" }))];
  const all = [...mine, { ...session("far"), projectId: "q" }, ...others];
  const helpers8 = [...["a", "b", "c"].map((id) => helper(id, "lead")), ...others.map((o) => helper(o.id, "far"))];
  const lead = tree(all, helpers8, "p", { perSession: 4, onComputer: 8 })[0]!;
  assert.match(nodeLine(lead, "manager"), /, 8 of 8 helpers on this machine, the most at once: another starts when one is ended$/);
  // Its helpers start none of their own, so they are not told it: one line in a team, not one a helper.
  const lines = tree(all, helpers8, "p", { perSession: 4, onComputer: 8 }).map((n) => nodeLine(n, "worker"));
  assert.equal(lines.filter((l) => /on this machine/.test(l)).length, 1, lines.join("\n"));
  // At its own limit too, its own is said: that one names what to end.
  assert.match(nodeLine(tree(all, helpers8, "p", { perSession: 3, onComputer: 8 })[0]!, "manager"), /3 of 3 helpers running/);
  // One fewer on the computer, nothing.
  assert.doesNotMatch(nodeLine(tree(all, helpers8.slice(0, 7), "p", { perSession: 4, onComputer: 8 })[0]!, "manager"), /on this machine/);
});

test("on the desk a helper moved to a local model says so in Team, and loses the mark when it moves back", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.providers = [{ id: "loc", name: "Local", kind: "ollama", model: "qwen3:30b", port: 11435 }];
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead");
  const api = host.addSession(p.id, "api", { parentId: lead.id, state: "working", provider: "loc", movedFrom: "anthropic" });
  host.team = { helpers: [{ sessionId: api.id, parentId: lead.id, name: "api", state: "working", finished: false, readByParent: false }], pending: [] };
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 2);
  const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => view.unmount());
  const badge = () => [...view.root.querySelectorAll(".team-node")].find((b) => b.querySelector("b")?.textContent?.startsWith("api"))?.querySelector(".provider-badge")?.textContent;
  await until(() => badge() === "Local");
  host.setSession(api.id, { provider: "anthropic", movedFrom: undefined });
  await until(() => badge() === undefined);
});

for (const phone of [false, true]) {
  test(`${phone ? "the phone's" : "the desk's"} Team: what a helper returned that could not be read says so with Try again, not as nothing returned`, { timeout: 20000 }, async (t) => {
    const host = new FakeHost();
    const p = host.addProject("orchard", "/o");
    const lead = host.addSession(p.id, "Lead");
    const login = host.addSession(p.id, "login", { parentId: lead.id, checkout: "/o-login", state: "idle" });
    host.team = { helpers: [helper(login.id, lead.id, { name: "login", finished: true })], pending: [] };
    host.results.set(lead.id, [{ sessionId: login.id, finalMessage: "Done here", branch: "login", commits: [], files: [], finishedAt: "2026-12-12T10:00:00Z", readByParent: true }]);
    host.failing.add("team.results");
    const app = deskController(createClient(host.connect), memoryStorage(), 1400);
    t.after(() => app.dispose());
    await until(() => (app.state.sessions?.length ?? 0) === 2);
    await settled(() => app.switchProject(p.id));
    const view = await mount(h(App.Provider, { value: app }, phone ? h(PhoneTeam, { onOpen: () => {}, onBranch: () => {}, onReview: () => {}, onBack: () => {} }) : h(TeamTab, {})));
    t.after(() => view.unmount());
    if (phone) {
      await until(() => [...view.root.querySelectorAll(".phone-row")].some((r) => r.textContent!.includes("Lead")));
      await settled(() => [...view.root.querySelectorAll<HTMLButtonElement>(".phone-row")].find((r) => r.textContent!.includes("Lead"))!.click());
    }
    await until(() => view.root.textContent!.includes("Cannot read what was returned to Lead"));
    host.failing.delete("team.results");
    await settled(() => button(view.root, "Try again").click());
    await until(() => view.root.textContent!.includes("Done here"));
    assert.ok(!view.root.textContent!.includes("Cannot read what was returned"));
  });
}

test("the Team tool's summary has Show in Team, the tab with the helpers' answers and branches, which its rows do not open", { timeout: 20000 }, async (t) => {
  const { app } = await teamDesk(t, (lead, a) => ({ helpers: [helper(a, lead, { finished: true })], pending: [] }));
  const view = await mount(h(App.Provider, { value: app }, h(TeamTool, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".team-summary"));
  assert.ok(!app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "team")));
  await settled(() => button(view.root.querySelector<HTMLElement>(".team-summary")!.parentElement!, "Show in Team").click());
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "team")));
});

test("an ask's Worktree line says whose files a helper with none works on", async () => {
  const { worktreeFact } = await import("../src/team/SpawnAsk.tsx");
  assert.equal(worktreeFact({ parent: "Lead", worktree: "readme" }), "new, readme");
  assert.equal(worktreeFact({ parent: "Lead", worktree: "readme", repos: ["api", "web"] }), "new, readme of api, web");
  assert.equal(worktreeFact({ parent: "Lead" }), 'none, so it works on the same files as "Lead"');
});

test("the fake host starts with the machine's own roles, so walks and demos match a first start", async () => {
  const { readFileSync } = await import("node:fs");
  const { join } = await import("node:path");
  const go = readFileSync(join(process.cwd(), "..", "internal", "spawn", "roles.go"), "utf8");
  const machine = [...go.matchAll(/\{ID: "([^"]+)", Name: "([^"]+)",( MaySpawn: true,)? Briefing: "([^"]+)"\}/g)].map((m) => ({ id: m[1], name: m[2], maySpawn: !!m[3], briefing: m[4] }));
  assert.equal(machine.length, 3);
  assert.deepEqual(new FakeHost().roles, machine);
});

test("the fake host, as the host, runs no more helpers than its machine's limit", () => {
  const host = new FakeHost();
  const nine = Array.from({ length: 9 }, (_, i) => helper(`h${i}`, "lead"));
  assert.throws(() => (host.team = { helpers: nine, pending: [] }), /runs at most 8 helpers, as the host does, not 9/);
  host.team = { helpers: [...nine.slice(0, 8), helper("h8", "lead", { state: "exited" })], pending: [] };
  host.team = { helpers: nine, pending: [], onComputer: 12 };
  assert.equal(host.team.helpers.length, 9);
});
