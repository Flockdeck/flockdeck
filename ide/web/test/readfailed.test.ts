// A view whose first read fails says why and offers Try again, rather than
// an empty view that looks valid; Try again reads once more and shows it.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h, type VNode } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import type { Controller } from "../src/app/controller.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { GitLogTab } from "../src/gitlog/GitLog.tsx";
import { StashesTab } from "../src/gitlog/Stashes.tsx";
import { BranchesDialog } from "../src/gitlog/Branches.tsx";
import { PushDialog } from "../src/changes/Push.tsx";
import { button, mount, settled, until } from "./dom.ts";

const hasButton = (root: HTMLElement, label: string) => [...root.querySelectorAll("button")].some((b) => b.textContent?.trim() === label);

const views: { name: string; method: string; view: () => VNode<any>; shown: string }[] = [
  { name: "the git log", method: "vcs.log", view: () => h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } }), shown: "Return the failing field" },
  { name: "the stashes", method: "vcs.stashes", view: () => h(StashesTab, { checkout: "" }), shown: "No stashes" },
  { name: "the branches", method: "vcs.refs", view: () => h(BranchesDialog, { close: () => {} }), shown: "main" },
  { name: "what a push sends", method: "vcs.pushPlan", view: () => h(PushDialog, { close: () => {} }), shown: "Push" },
];

for (const v of views) {
  test(`${v.name}: a failed first read offers Try again, which reads again`, { timeout: 20000 }, async (t) => {
    const host = new FakeHost();
    host.addProject("orchard", "/work/orchard");
    host.commits = [{ id: "3f9c1a2", parents: ["1"], author: "Claude", email: "", date: "2026-03-01T10:00:00Z", subject: "Return the failing field" }];
    host.failing.add(v.method);
    const app: Controller = deskController(createClient(host.connect), memoryStorage());
    t.after(() => app.dispose());
    await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
    const view = await mount(h(App.Provider, { value: app }, v.view()));
    t.after(() => view.unmount());
    await until(() => hasButton(view.root, "Try again")).catch(() => assert.fail(`no Try again in: ${view.root.textContent}`));
    assert.match(view.root.textContent!, /The machine is busy/);
    host.failing.delete(v.method);
    await settled(() => button(view.root, "Try again").click());
    await until(() => !hasButton(view.root, "Try again")).catch(() => assert.fail(`still: ${view.root.textContent}`));
    assert.ok(view.root.textContent!.includes(v.shown), view.root.textContent!);
  });
}

test("a read the machine refuses for what is there says what to change, and offers no Try again", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  host.refusing.set("vcs.pushPlan", { code: "conflict", message: "there is no remote to push to, or more than one and none called origin" });
  const app: Controller = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
  const view = await mount(h(App.Provider, { value: app }, h(PushDialog, { close: () => {} })));
  t.after(() => view.unmount());
  await until(() => /no remote to push to/i.test(view.root.textContent!));
  assert.ok(!hasButton(view.root, "Try again"), "trying again would be refused again");
});

test("in a folder with no git, a git view offers to make it a repository, not Try again", { timeout: 20000 }, async (t) => {
  for (const minor of [17, undefined]) {
    const host = new FakeHost();
    if (minor) host.minor = minor;
    host.addProject("orchard", "/work/orchard");
    host.notGit = true;
    host.refusing.set("vcs.log", { code: "not_found", message: "this folder is not a git repository", reason: "not_repo" });
    const app: Controller = deskController(createClient(host.connect), memoryStorage());
    t.after(() => app.dispose());
    await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
    const view = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
    t.after(() => view.unmount());
    await until(() => view.root.textContent!.includes("This folder is not a git repository")).catch(() => assert.fail(`minor ${minor}: ${view.root.textContent}`));
    assert.ok(hasButton(view.root, "Create a git repository"));
    assert.ok(!hasButton(view.root, "Try again"));
  }
});

test("a read with no answer after a while (10 s) says so and offers Try again, which asks once more and keeps waiting", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  host.commits = [{ id: "3f9c1a2", parents: ["1"], author: "Claude", email: "", date: "2026-03-01T10:00:00Z", subject: "Return the failing field" }];
  host.holding.add("vcs.log");
  const app: Controller = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  assert.equal(app.stillWaiting, 10_000);
  // The wait is shortened, so that the test does not wait 10 s.
  app.stillWaiting = 1000;
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
  const view = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Loading the git log..."));
  assert.ok(!view.root.textContent!.includes("Still waiting"), "not before the wait");
  await until(() => view.root.textContent!.includes("Still waiting for the machine."));
  assert.ok(view.root.textContent!.includes("Loading the git log..."), "the read is not cut off");
  assert.equal(view.root.textContent!.split("Still waiting for the machine.").length, 2, "said once, with Try again");
  await settled(() => button(view.root, "Try again").click());
  assert.ok(!view.root.textContent!.includes("Still waiting"), "the new read has its own 10 s");
  // A held call is counted once it is answered.
  host.holding.delete("vcs.log");
  await settled(() => host.release());
  await until(() => view.root.textContent!.includes("Return the failing field"));
  assert.equal(host.calls.filter((c) => c.method === "vcs.log").length, 2, "Try again asked once more");
});

test("the phone: a failed devices list and a failed file diff say so with Try again, not as empty", { timeout: 20000 }, async (t) => {
  const { More } = await import("../src/phone/more/More.tsx");
  const { Hunks } = await import("../src/phone/review/Hunks.tsx");
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", { "a.ts": "a\n" });
  host.failing.add("devices.list");
  host.failing.add("vcs.diff");
  const app: Controller = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
  const more = await mount(h(App.Provider, { value: app }, h(More, { onWhatsNew: () => {} })));
  t.after(() => more.unmount());
  await until(() => more.root.textContent!.includes("Cannot list the devices"));
  const change = { path: "a.ts", index: ".", worktree: "M", conflict: false };
  const hunks = await mount(h(App.Provider, { value: app }, h(Hunks, { change, checkout: "" })));
  t.after(() => hunks.unmount());
  await until(() => hasButton(hunks.root, "Try again")).catch(() => assert.fail(`no Try again in: ${hunks.root.textContent}`));
  host.failing.delete("devices.list");
  host.failing.delete("vcs.diff");
  await settled(() => button(more.root, "Try again").click());
  await until(() => !more.root.textContent!.includes("Cannot list the devices"));
  await settled(() => button(hunks.root, "Try again").click());
  await until(() => !hasButton(hunks.root, "Try again"));
});

test("a view still loading after the window's wait says it is still waiting for the machine, unless it says so itself", { timeout: 20000 }, async (t) => {
  const { Loading } = await import("../src/app/loading.tsx");
  const { Updates } = await import("../src/settings/Updates.tsx");
  const host = new FakeHost();
  host.holding.add("host.updateStatus");
  const app: Controller = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  app.stillWaiting = 600;
  await until(() => app.state.conn.status === "connected");
  // A read of its own, with no Try again: Updates.
  const view = await mount(h(App.Provider, { value: app }, h(Updates, null)));
  t.after(() => view.unmount());
  await until(() => view.root.textContent === "Loading...");
  await until(() => view.root.textContent === "Loading... Still waiting for the machine.");
  assert.ok(view.root.querySelector("[role=status]")?.textContent?.endsWith("Still waiting for the machine."), "a screen reader is told");
  // One that says it itself is left as it is.
  const quiet = await mount(h(App.Provider, { value: app }, h(Loading, { text: "Connecting...", waits: false })));
  t.after(() => quiet.unmount());
  await new Promise((r) => setTimeout(r, 900));
  assert.equal(quiet.root.textContent, "Connecting...");
  host.holding.delete("host.updateStatus");
  await settled(() => host.release());
});
