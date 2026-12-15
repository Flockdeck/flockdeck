// The log, a commit's files and the ways to open them.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { tabMenu } from "../src/app/TabStrip.tsx";
import { tabId, type Tab } from "../src/app/layout.ts";
import { Histories } from "../src/phone/files/Histories.tsx";
import { CommitTab, GitLogTab } from "../src/gitlog/GitLog.tsx";
import { DiffTab } from "../src/changes/DiffTab.tsx";
import { whenText } from "../src/gitlog/model.ts";
import { BranchPick } from "../src/gitlog/BranchPick.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import type { Role } from "../../proto/ts/proto.ts";
import { button, clipboard, mount, settled, until, window } from "./dom.ts";

const commit = (n: number) => ({
  id: String(n).repeat(40).slice(0, 40),
  parents: [],
  author: "Ada",
  email: "ada@example.com",
  date: "2026-03-0" + n + "T10:00:00Z",
  subject: "Change " + n,
});

async function setup(role: Role = "owner") {
  const host = new FakeHost();
  host.role = role;
  host.addProject("orchard", "/work/orchard", { "a.txt": "a\n" });
  host.commits = [commit(3), commit(2), commit(1)];
  host.commitFiles.set(commit(2).id, [{ path: "a.txt", status: "M" }]);
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  return { host, app };
}

test("Load more adds the next page of the log under the first", { timeout: 20000 }, async (t) => {
  const { host, app } = await setup();
  t.after(() => app.dispose());
  host.logPage = 2;
  const view = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => view.unmount());
  await settled();
  const shown = () => [...view.root.querySelectorAll(".change-path")].map((b) => b.textContent);
  assert.deepEqual(shown(), ["Change 3", "Change 2"]);
  const more = button(view.root, "Load more");
  more.focus();
  await settled(() => more.click());
  assert.deepEqual(shown(), ["Change 3", "Change 2", "Change 1"]);
  // Load more is gone with the last page; the focus goes on to what it loaded, and a screen reader hears how much.
  assert.ok(document.activeElement === button(view.root, "Change 1"), document.activeElement?.outerHTML);
  assert.ok(view.root.querySelector("[role=status]")?.textContent === "1 more commit loaded.");
  assert.equal(host.calls.filter((c) => c.method === "vcs.log").at(-1)?.params.cursor, "2");
  assert.equal(view.root.textContent?.includes("Load more"), false, "the last page has no more");
  await settled(() => button(view.root, "Change 1").click());
  assert.equal(tabId(app.activeTab()!), tabId({ kind: "commit", checkout: "", commit: commit(1).id }));
});

test("a commit subject with a hidden character shows it spelled out", { timeout: 20000 }, async (t) => {
  const { host, app } = await setup();
  t.after(() => app.dispose());
  host.commits = [{ ...commit(1), subject: "Fix \u202etxt.exe" }];
  const view = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => view.unmount());
  await settled();
  assert.equal(view.root.querySelector(".change-path")?.textContent, "Fix \\u{202e}txt.exe");
});

test("a commit says when its id is copied, and a file of it opens that commit's diff of it", { timeout: 20000 }, async (t) => {
  const { host, app } = await setup();
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(CommitTab, { tab: { kind: "commit", checkout: "", commit: commit(2).id } })));
  t.after(() => view.unmount());
  await settled();
  const written = clipboard(t, async () => "");
  await settled(() => button(view.root, `Copy id ${commit(2).id.slice(0, 8)}`).click());
  assert.deepEqual(written, [commit(2).id]);
  assert.ok(view.root.querySelector("[role=status]")?.textContent === "Copied the commit id.", "a screen reader hears that it copied");
  await settled(() => button(view.root, "a.txt").click());
  const tab = app.activeTab() as Extract<Tab, { kind: "diff" }>;
  assert.deepEqual(tab, { kind: "diff", path: "a.txt", checkout: "", commit: commit(2).id });

  const diff = await mount(h(App.Provider, { value: app }, h(DiffTab, { tab })));
  t.after(() => diff.unmount());
  await settled();
  assert.equal(host.calls.filter((c) => c.method === "vcs.diff").at(-1)?.params.commit, commit(2).id);
  assert.ok(diff.root.textContent?.includes("Left: before. Right: after."));
});

test("a file tab's menu shows the file's git history", { timeout: 20000 }, async (t) => {
  const { app } = await setup();
  t.after(() => app.dispose());
  const file: Tab = { kind: "file", path: "a.txt", checkout: "" };
  app.open(file);
  const items = tabMenu(app, file, [file]).map((i) => i.label);
  assert.deepEqual(items.slice(items.indexOf("Local history"), items.indexOf("Local history") + 2), ["Local history", "Show git history"]);
  tabMenu(app, file, [file]).find((i) => i.label === "Show git history")!.run();
  assert.deepEqual(app.activeTab(), { kind: "gitLog", checkout: "", path: "a.txt" });
});

test("a commit's diff stays open when the file is deleted or renamed", { timeout: 20000 }, async (t) => {
  const { app } = await setup();
  t.after(() => app.dispose());
  const old: Tab = { kind: "diff", path: "a.txt", checkout: "", commit: commit(2).id };
  const now: Tab = { kind: "diff", path: "a.txt", checkout: "" };
  app.open(old);
  app.open(now);
  app.pathMoved("", "a.txt");
  const open = app.state.layout.groups.flatMap((g) => g.tabs.map(tabId));
  assert.deepEqual(open, [tabId(old)]);
});

test("a date shows its year only when it is not this year's", () => {
  const now = new Date("2026-06-01T00:00:00Z");
  assert.doesNotMatch(whenText("2026-03-02T10:00:00Z", now), /2026/);
  assert.match(whenText("2025-03-02T10:00:00Z", now), /2025/);
});

test("a commit a session made says so by its author, and one no session is known to have made does not", { timeout: 20000 }, async (t) => {
  const { host, app } = await setup();
  t.after(() => app.dispose());
  host.commits = [{ ...commit(3), session: "Figs" }, commit(2)];
  const log = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => log.unmount());
  await settled();
  const lines = [...log.root.querySelectorAll(".list-line")].map((l) => l.textContent ?? "");
  assert.match(lines[0]!, /^Ada by Figs, /);
  assert.match(lines[1]!, /^Ada, /);

  const shown = await mount(h(App.Provider, { value: app }, h(CommitTab, { tab: { kind: "commit", checkout: "", commit: commit(3).id } })));
  t.after(() => shown.unmount());
  await settled();
  assert.match(shown.root.querySelector(".crumbs")?.textContent ?? "", /^Ada by Figs, /);
});

test("a merge commit says it is one in the log, and one commit does not", { timeout: 20000 }, async (t) => {
  const { host, app } = await setup();
  t.after(() => app.dispose());
  host.commits = [{ ...commit(3), parents: [commit(2).id, "f".repeat(40)] }, commit(2)];
  const log = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => log.unmount());
  await settled();
  const lines = [...log.root.querySelectorAll(".list-line")].map((l) => l.textContent ?? "");
  assert.match(lines[0]!, /^Merge of 2 branches · Ada, /);
  assert.match(lines[1]!, /^Ada, /);
});

/** The branch picker, once the branch names have arrived. */
async function picker(root: HTMLElement): Promise<HTMLSelectElement> {
  for (let i = 0; i < 50 && !root.querySelector(".gitlog-branch select"); i++) await settled();
  return root.querySelector<HTMLSelectElement>(".gitlog-branch select")!;
}

test("a watch device picks a branch, and its log opens as its own tab", { timeout: 20000 }, async (t) => {
  const { host, app } = await setup("watch");
  t.after(() => app.dispose());
  host.branches = ["main", "side"];
  host.branchCommits.set("side", [{ ...commit(4), subject: "On side" }]);
  const view = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => view.unmount());
  await settled();
  const select = await picker(view.root);
  assert.deepEqual([...select.options].map((o) => o.textContent), ["This folder", "main", "side"]);
  select.value = "side";
  await settled(() => select.dispatchEvent(new Event("input", { bubbles: true })));
  assert.equal(tabId(app.activeTab()!), tabId({ kind: "gitLog", checkout: "", ref: "side" }));
});

test("on the phone a branch's log opens on top, and Back returns to the checkout's", { timeout: 20000 }, async (t) => {
  const { host, app } = await setup();
  t.after(() => app.dispose());
  host.branches = ["main", "side"];
  host.branchCommits.set("side", [{ ...commit(4), subject: "On side" }]);
  host.commitFiles.set(commit(4).id, [{ path: "a.txt", status: "M" }]);
  const view = await mount(
    h(App.Provider, { value: app }, h(Histories, { first: { kind: "gitLog", checkout: "", path: "a.txt" }, onClose: () => {}, onOpenFile: () => {} })),
  );
  t.after(() => view.unmount());
  const text = () => view.root.textContent ?? "";
  await until(() => text().includes("Change 2"));
  assert.ok(text().includes("Commits that changed a.txt"), text());
  const select = await picker(view.root);
  select.value = "side";
  await settled(() => select.dispatchEvent(new Event("input", { bubbles: true })));
  await settled();
  assert.ok(text().includes("Commits of side that changed a.txt") && text().includes("On side"), text());
  assert.equal(view.root.querySelector<HTMLSelectElement>(".gitlog-branch select")!.value, "side");
  await settled(() => button(view.root, "Back").click());
  assert.ok(text().includes("Commits that changed a.txt"), text());
});

test("a page that Load more asked for before the filter changed is not added to the filtered log", { timeout: 20000 }, async (t) => {
  const { host, app } = await setup();
  t.after(() => app.dispose());
  host.logPage = 2;
  const view = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => view.unmount());
  await settled();
  const shown = () => [...view.root.querySelectorAll(".change-path")].map((b) => b.textContent);
  let release!: () => void;
  const held = new Promise<void>((r) => (release = r));
  const call = app.transport.call.bind(app.transport);
  app.transport.call = ((method: string, params: { cursor?: string }) =>
    method === "vcs.log" && params.cursor ? held.then(() => call(method as never, params as never)) : call(method as never, params as never)) as typeof app.transport.call;
  await settled(() => button(view.root, "Load more").click());
  const field = [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Filter by path")!.control as HTMLInputElement;
  await settled(() => {
    field.value = "a.txt";
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await until(() => shown().join() === "Change 2");
  release();
  await settled();
  await settled();
  assert.deepEqual(shown(), ["Change 2"]);
});

test("a branch pick lists a branch made after it showed, on a device that only watches too", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.role = "watch";
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(BranchPick, { label: "Branch", value: "", first: "This checkout", onPick: () => {} })));
  t.after(() => view.unmount());
  const names = () => [...view.root.querySelectorAll("option")].map((o) => o.textContent);
  await until(() => names().includes("main"));
  host.branches.push("idea");
  host.emit("vcs.changed", { projectId: p.id });
  await until(() => names().includes("idea"));
});
