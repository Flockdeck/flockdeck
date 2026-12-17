// A helper that stopped without an answer: its session has ended, and its
// work is in its worktree, which the host names (minor 25). Team offers
// Review branch and Discard work, on the desk and the phone.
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
import { withCheckout, type Node } from "../src/team/model.ts";
import { PhoneShell } from "../src/phone/app/PhoneShell.tsx";
import { window } from "./dom.ts";
import { deskController } from "./deskapp.ts";
import { mount, settled, until } from "./dom.ts";

const path = "/work/orchard-wt/api";

/** A lead whose helper api stopped without an answer, leaving two commits in its worktree; kept says the host names its worktree. */
async function stoppedHelper(t: { after(f: () => unknown): void }, width: number, kept = true, finished = false) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const lead = host.addSession(p.id, "Lead");
  host.worktrees.push({ path, branch: "api", made: true, kept: "not merged", ahead: 2 });
  host.team = { helpers: [{ sessionId: "gone", parentId: lead.id, name: "api", state: "exited", finished, readByParent: false, ...(kept && { checkout: path, branch: "api" }) }], pending: [] };
  const app = deskController(createClient(host.connect), memoryStorage(), width);
  t.after(() => app.dispose());
  await until(() => app.state.sessions?.length === 1 && app.state.projectId === p.id);
  await app.forecast.load(p.id);
  return { app, projectId: p.id };
}

const named = (root: Element, label: string) => root.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`);
const byText = (root: Element, text: string) => [...root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === text);

test("on the desk a helper that stopped without an answer offers its branch to review and its work to discard", { timeout: 20000 }, async (t) => {
  const { app } = await stoppedHelper(t, 1280);
  const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => view.unmount());
  const node = () => [...view.root.querySelectorAll<HTMLButtonElement>(".team-node")].find((b) => b.querySelector("b")?.textContent === "api");
  await until(() => /stopped without an answer/.test(node()?.textContent ?? ""));
  await settled(() => node()!.click());
  await until(() => !!named(view.root, "Discard work of api"));
  await settled(() => named(view.root, "Discard work of api")!.click());
  await until(() => app.state.dialog?.kind === "confirm");
  assert.equal(app.state.dialog?.kind === "confirm" && app.state.dialog.action, "Discard work");
  app.store.set({ dialog: undefined });
  await settled(() => byText(view.root, "Review branch")!.click());
  assert.equal(app.state.reviewCheckout, path);
});

test("on the phone a helper that stopped without an answer offers Review branch and Discard work", { timeout: 20000 }, async (t) => {
  const { app, projectId } = await stoppedHelper(t, 390);
  const reviewed: [string, string][] = [];
  const view = await mount(h(App.Provider, { value: app }, h(PhoneTeam, { onOpen: () => {}, onBranch: () => {}, onReview: (p, c) => reviewed.push([p, c]), onBack: () => {} })));
  t.after(() => view.unmount());
  const row = () => [...view.root.querySelectorAll<HTMLButtonElement>(".phone-row")].find((b) => b.querySelector("b")?.textContent === "api");
  await until(() => !!row());
  await settled(() => row()!.click());
  await until(() => !!named(view.root, "Discard work of api"));
  await settled(() => named(view.root, "Review branch of api")!.click());
  assert.deepEqual(reviewed, [[projectId, path]]);
});

test("a stopped helper from a host before minor 25, which names no worktree, offers neither", { timeout: 20000 }, async (t) => {
  const { app } = await stoppedHelper(t, 1280, false);
  const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => view.unmount());
  const node = () => [...view.root.querySelectorAll<HTMLButtonElement>(".team-node")].find((b) => b.querySelector("b")?.textContent === "api");
  await until(() => !!node());
  await settled(() => node()!.click());
  await new Promise((r) => setTimeout(r, 100));
  assert.ok(!byText(view.root, "Review branch"));
  assert.ok(!named(view.root, "Discard work of api"));
});

test("from the phone's Team, a stopped helper's Review branch opens Review on its worktree", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const { app } = await stoppedHelper(t, 390);
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  const team = () => [...view.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => /^Team: 1 helper/.test(b.textContent ?? ""));
  await until(() => !!team());
  await settled(() => team()!.click());
  const row = () => [...view.root.querySelectorAll<HTMLButtonElement>(".phone-row")].find((b) => b.querySelector("b")?.textContent === "api");
  await until(() => !!row());
  await settled(() => row()!.click());
  await until(() => !!named(view.root, "Review branch of api"));
  await settled(() => named(view.root, "Review branch of api")!.click());
  await until(() => app.state.checkout === path);
});

test("a helper that answered and ended has its branch to review, and no Discard: its answer is the reason to merge it", { timeout: 20000 }, async (t) => {
  const { app } = await stoppedHelper(t, 1280, true, true);
  const view = await mount(h(App.Provider, { value: app }, h(TeamTab, {})));
  t.after(() => view.unmount());
  const node = () => [...view.root.querySelectorAll<HTMLButtonElement>(".team-node")].find((b) => b.querySelector("b")?.textContent === "api");
  await until(() => !!node());
  await settled(() => node()!.click());
  await until(() => !!byText(view.root, "Review branch"));
  await new Promise((r) => setTimeout(r, 100));
  assert.ok(!named(view.root, "Discard work of api"));
});

test("a helper's worktree is the one the host names, and the one its result's branch is in only when the host names none", () => {
  const n = { id: "h", name: "api", state: "exited", finished: true, open: false, worktrees: [], files: 0, checkout: "", depth: 1 } as unknown as Node;
  assert.equal(withCheckout(n, "/found").checkout, "/found");
  assert.equal(withCheckout({ ...n, checkout: "/named" }, "/found").checkout, "/named");
  assert.equal(withCheckout(n, undefined).checkout, "");
});
