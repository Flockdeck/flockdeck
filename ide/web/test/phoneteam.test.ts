// The phone's team: helpers under the session that started them, what each
// is doing and returned, the way to a helper's branch and merge, and a push
// tap that opens the helper that has just finished.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { Helper } from "../../proto/ts/proto.ts";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { PhoneShell } from "../src/phone/app/PhoneShell.tsx";
import { indentOf, startedBy, teamText } from "../src/phone/team/model.ts";
import { maxIndent } from "../src/team/indent.ts";
import { button, mount, settled, until, window } from "./dom.ts";

const helper = (sessionId: string, parentId: string, patch: Partial<Helper> = {}): Helper => ({ sessionId, parentId, name: sessionId, state: "working", finished: false, readByParent: false, ...patch });

function team() {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead", { state: "working" });
  const fix = host.addSession(p.id, "fix-flag", { parentId: lead.id, checkout: "/w/fix", state: "finished", filesTouched: ["a.go", "b.go"] });
  host.team = { helpers: [helper(fix.id, lead.id, { name: "fix-flag", finished: true })], pending: [] };
  const app = new Controller(createClient(host.connect), memoryStorage());
  return { host, app, fix };
}

test("the Team entry counts the helpers and those finished", () => {
  assert.equal(teamText([{ finished: true }, { finished: false }]), "Team: 2 helpers, 1 finished");
  assert.equal(teamText([{ finished: false }]), "Team: 1 helper");
});

test("past two levels a team row is indented no further, and says who started it", () => {
  assert.equal(indentOf(maxIndent + 3), indentOf(maxIndent));
  assert.ok(indentOf(1) > indentOf(0) && indentOf(2) > indentOf(1));
  assert.equal(startedBy(maxIndent, "Lead"), undefined, "the indent still says it");
  assert.equal(startedBy(maxIndent + 1, "deep-fix"), "started by deep-fix");
});

test("on the phone a helper four levels down says who started it", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  let parent = host.addSession(p.id, "Lead", { state: "working" });
  const helpers: Helper[] = [];
  for (const name of ["one", "two", "three", "four"]) {
    const s = host.addSession(p.id, name, { parentId: parent.id, state: "working" });
    helpers.push(helper(s.id, parent.id, { name }));
    parent = s;
  }
  host.team = { helpers, pending: [] };
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  const entry = () => [...view.root.querySelectorAll<HTMLButtonElement>(".phone-row")].find((b) => b.textContent!.startsWith("Team: 4 helpers"));
  await until(() => !!entry());
  await settled(() => entry()!.click());
  const row = (name: string) => [...view.root.querySelectorAll<HTMLElement>(".phone-row")].find((r) => r.querySelector("b")?.textContent === name);
  await until(() => !!row("four"));
  assert.equal(row("four")!.style.paddingLeft, row("two")!.style.paddingLeft);
  assert.match(row("four")!.textContent!, /started by three/);
  assert.ok(![...row("two")!.querySelectorAll(".muted")].some((m) => /started by/.test(m.textContent!)), "the indent says it to the eye");
  assert.equal(row("two")!.querySelector(".sr")?.textContent, "started by one");
});

test("on the phone the team lists helpers under their parent, and a helper's branch has its merge card", { timeout: 20000 }, async (t) => {
  const { app } = team();
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  const text = () => view.root.textContent ?? "";
  await until(() => text().includes("Team: 1 helper, 1 finished"));
  const entry = [...view.root.querySelectorAll<HTMLButtonElement>(".phone-row")].find((b) => b.textContent!.startsWith("Team: 1 helper, 1 finished"))!;
  await settled(() => entry.click());
  await until(() => text().includes("fix-flag") && text().includes("2 files edited"));
  const rows = [...view.root.querySelectorAll<HTMLElement>(".phone-row")];
  const lead = rows.find((r) => r.textContent!.includes("Lead"))!;
  const fix = rows.find((r) => r.textContent!.includes("fix-flag"))!;
  assert.ok(parseInt(fix.style.paddingLeft) > parseInt(lead.style.paddingLeft), "the helper sits under its parent");
  await settled(() => fix.click());
  await settled(() => button(view.root, "Branch and merge").click());
  await until(() => text().includes("Merge into main"));
  assert.ok([...view.root.querySelectorAll("button")].some((b) => b.textContent === "Ask for changes..."));
});

test("a push tap with nothing waiting opens the helper that just finished on its branch", { timeout: 20000 }, async (t) => {
  const { app } = team();
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: true })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelector("h1")?.textContent === "fix-flag on its branch");
  await until(() => (view.root.textContent ?? "").includes("Merge into main"));
});

test("on the phone a helper in a worktree set opens each repository's branch and merge on its own", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead", { state: "working" });
  const login = host.addSession(p.id, "login", { parentId: lead.id, checkout: "/o-login", state: "finished" });
  host.team = { helpers: [helper(login.id, lead.id, { name: "login", finished: true, worktrees: ["/o-login/api", "/o-login/web"] })], pending: [] };
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  const text = () => view.root.textContent ?? "";
  await until(() => text().includes("Team: 1 helper, 1 finished"));
  await settled(() => [...view.root.querySelectorAll<HTMLButtonElement>(".phone-row")].find((b) => b.textContent!.startsWith("Team:"))!.click());
  await until(() => text().includes("login"));
  await settled(() => [...view.root.querySelectorAll<HTMLElement>(".phone-row")].find((r) => r.textContent!.includes("login"))!.click());
  const labels = [...view.root.querySelectorAll("button")].map((b) => b.textContent);
  assert.ok(!labels.includes("Branch and merge"), "the set's folder is no branch");
  // Each says whose it is, as the single branch's button does, among other helpers' results.
  assert.equal(button(view.root, "Branch and merge web").getAttribute("aria-label"), "Branch and merge web of login");
  await settled(() => button(view.root, "Branch and merge web").click());
  await until(() => text().includes("Merge into main"));
  assert.ok(host.calls.some((c) => (c.params as { checkout?: string })?.checkout === "/o-login/web"), "the merge card is web's worktree's");
});

test("on the phone a set's session row opens its first worktree's branch, with the way to the others and Review of the one shown", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead", { state: "working" });
  const login = host.addSession(p.id, "login", { parentId: lead.id, checkout: "/o-login", state: "idle" });
  host.team = { helpers: [helper(login.id, lead.id, { name: "login", worktrees: ["/o-login/api", "/o-login/web"] })], pending: [] };
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  const text = () => view.root.textContent ?? "";
  await until(() => text().includes("Team: 1 helper"));
  await settled(() => view.root.querySelector<HTMLButtonElement>('[aria-label="Branch: what login did"]')!.click());
  await until(() => text().includes("Branch of web"));
  assert.ok(host.calls.some((c) => (c.params as { checkout?: string })?.checkout === "/o-login/api"), "the first worktree is shown");
  await settled(() => button(view.root, "Branch of web").click());
  await until(() => text().includes("Branch of api"));
  await settled(() => button(view.root, "Review").click());
  await until(() => app.state.checkout === "/o-login/web");
});
