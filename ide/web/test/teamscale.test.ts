// Team with a lead and 1, 5 and 20 helpers, on the desk and the phone: what
// each is doing in a line, the one that needs the person standing out, and
// where each finished branch stands for merging, with the way to it.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Team as PhoneTeam } from "../src/phone/team/Team.tsx";
import { TeamTab } from "../src/team/TeamTab.tsx";
import { PhoneShell } from "../src/phone/app/PhoneShell.tsx";
import { window } from "./dom.ts";
import type { Helper, Result } from "../../proto/ts/proto.ts";
import { deskController } from "./deskapp.ts";
import { mount, settled, until } from "./dom.ts";
import { ruleOf } from "./webfiles.ts";

const tree = (name: string) => `/work/orchard-wt/${name}`;

/**
 * A lead with n helpers, each in a worktree of its own: h0 waits for a
 * permission, h1 has finished, h2 finished and its session ended, h3 to h6
 * work, and from h7, past the most that run at once, each finished and
 * ended. h1 can land first; h2 merges cleanly, and then h0 needs a rebase.
 */
async function team(t: { after(f: () => unknown): void }, n: number, width: number) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const lead = host.addSession(p.id, "Lead");
  const helpers: Helper[] = [];
  const results: Result[] = [];
  const result = (sessionId: string, branch: string): Result => ({ sessionId, finalMessage: "Done", branch, commits: ["c1"], files: ["a.go"], finishedAt: "2026-12-12T10:00:00Z", readByParent: true });
  for (let i = 0; i < n; i++) {
    const name = `h${i}`;
    host.worktrees.push({ path: tree(name), branch: name, ahead: 1 });
    if (i === 2 || i >= 7) {
      helpers.push({ sessionId: `gone-${name}`, parentId: lead.id, name, state: "exited", finished: true, readByParent: true });
      results.push(result(`gone-${name}`, name));
      continue;
    }
    const s = host.addSession(p.id, name, { parentId: lead.id, checkout: tree(name), ...(i === 0 ? { state: "waiting", waitingFor: "permission" } : i === 1 ? { state: "idle" } : { state: "working" }) });
    helpers.push({ sessionId: s.id, parentId: lead.id, name, state: s.state, finished: i === 1, readByParent: true });
    if (i === 1) results.push(result(s.id, name));
  }
  host.team = { helpers, pending: [] };
  host.results.set(lead.id, results);
  host.order = [
    { path: tree("h1"), clean: true },
    { path: tree("h2"), clean: true, breaks: [{ path: tree("h0"), files: ["a.go"] }] },
  ];
  const app = deskController(createClient(host.connect), memoryStorage(), width);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 1 + Math.min(n, 7) - (n > 2 ? 1 : 0) && app.state.projectId === p.id);
  await app.forecast.load(p.id);
  return { host, app, projectId: p.id };
}

/** The button whose spoken name is label. */
const named = (root: Element, label: string) => root.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`);

const rowOf = (root: Element, rows: string, name: string) => [...root.querySelectorAll<HTMLElement>(rows)].find((b) => b.querySelector("b")?.firstChild?.textContent === name);

test("Team on the desk says what 20 helpers are doing in a line, marks the one that waits, and where each branch stands for merging", { timeout: 30000 }, async (t) => {
  const { app } = await team(t, 20, 1280);
  const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => view.unmount());
  await until(() => /^20 helpers/.test(view.root.querySelector(".team-summary")?.textContent ?? ""));
  assert.equal(view.root.querySelector(".team-summary")!.textContent, "20 helpers: 1 waiting, 4 working, 15 finished");
  // The 14 whose sessions ended fold into one row.
  assert.ok([...view.root.querySelectorAll(".team-fold")].some((f) => f.textContent === "14 ended helpers"));
  // The one waiting stands out among the twenty, its line and its box; the others do not.
  const waiting = rowOf(view.root, ".team-node", "h0")!;
  assert.ok(waiting.classList.contains("team-needs"));
  assert.ok(waiting.querySelector(".list-line")!.classList.contains("is-waiting"));
  assert.equal(view.root.querySelectorAll(".team-node.team-needs").length, 1);
  assert.match(ruleOf("src/team/team.css", ".team-node.team-needs"), /border-color: var\(--y\)/);
  // Where each branch stands, and which can merge first.
  await until(() => /merges cleanly now/.test(rowOf(view.root, ".team-node", "h1")?.textContent ?? ""));
  assert.ok([...view.root.querySelectorAll(".team-summary")].some((p) => p.textContent === "Can land first, breaking no other branch: h1."));
  // Lead's results: the helper whose session ended still has its branch, its merge order and the way to it.
  await until(() => !!named(view.root, "Review branch of h2"));
  const h2 = [...view.root.querySelectorAll(".team-result")].find((r) => r.textContent!.startsWith("h2,"))!;
  assert.match(h2.querySelector(".muted")!.textContent!, /^h2, 1 commit, 1 file, merges cleanly now; then h0 \(a\.go\) needs a rebase$/);
  await settled(() => named(view.root, "Review branch of h2")!.click());
  assert.equal(app.state.reviewCheckout, tree("h2"));
});

test("Team on the phone says what 5 helpers are doing, marks the one that waits, and reviews an ended helper's branch", { timeout: 30000 }, async (t) => {
  const { app, projectId } = await team(t, 5, 390);
  const reviewed: [string, string][] = [];
  const view = await mount(h(App.Provider, { value: app }, h(PhoneTeam, { onOpen: () => {}, onBranch: () => {}, onReview: (p, c) => reviewed.push([p, c]), onBack: () => {} })));
  t.after(() => view.unmount());
  await until(() => [...view.root.querySelectorAll("p")].some((p) => p.textContent === "5 helpers: 1 waiting, 2 working, 2 finished"));
  assert.ok(rowOf(view.root, ".phone-row", "h0")!.querySelector(".phone-row-text > .is-waiting"), "the one waiting stands out");
  assert.ok(!rowOf(view.root, ".phone-row", "h3")!.querySelector(".phone-row-text > .is-waiting"));
  await until(() => /merges cleanly now/.test(rowOf(view.root, ".phone-row", "h1")?.textContent ?? ""));
  assert.ok([...view.root.querySelectorAll("p")].some((p) => p.textContent === "Can land first, breaking no other branch: h1."));
  await settled(() => rowOf(view.root, ".phone-row", "Lead")!.click());
  await until(() => !!named(view.root, "Review branch of h2"));
  await settled(() => named(view.root, "Review branch of h2")!.click());
  assert.deepEqual(reviewed, [[projectId, tree("h2")]]);
});

test("Team with 1 helper says so, and offers no merge order before one has finished", { timeout: 30000 }, async (t) => {
  const { app } = await team(t, 1, 1280);
  const desk = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => desk.unmount());
  await until(() => desk.root.querySelector(".team-summary")?.textContent === "1 helper: 1 waiting");
  assert.equal(desk.root.querySelectorAll(".team-summary").length, 1, "no Can land first");
  const phone = await mount(h(App.Provider, { value: app }, h(PhoneTeam, { onOpen: () => {}, onBranch: () => {}, onReview: () => {}, onBack: () => {} })));
  t.after(() => phone.unmount());
  await until(() => [...phone.root.querySelectorAll("p")].some((p) => p.textContent === "1 helper: 1 waiting"));
  assert.ok(![...phone.root.querySelectorAll("p")].some((p) => p.textContent!.startsWith("Can land first")));
});

test("from the phone's Team, an ended helper's Review branch opens Review on its worktree", { timeout: 30000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const { app } = await team(t, 5, 390);
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  const tap = (text: RegExp) => [...view.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => text.test(b.textContent ?? ""));
  await until(() => !!tap(/^Team: 5 helpers/));
  await settled(() => tap(/^Team: 5 helpers/)!.click());
  await until(() => !!rowOf(view.root, ".phone-row", "Lead"));
  await settled(() => rowOf(view.root, ".phone-row", "Lead")!.click());
  await until(() => !!named(view.root, "Review branch of h2"));
  await settled(() => named(view.root, "Review branch of h2")!.click());
  await until(() => app.state.checkout === tree("h2"));
  await until(() => view.root.querySelector(".phone-tabs [aria-current]")?.textContent === "Review");
});
