import { test } from "node:test";
import assert from "node:assert/strict";
import { StaleBehind, behindText, ignoredText, landFirst, orderText, sharedText, stateText, takenBranches, treeName } from "../src/trees/model.ts";
import { shared } from "../src/trees/shared.ts";
import { sizeText } from "../src/app/text.ts";
import type { Session, Worktree } from "../../proto/ts/proto.ts";
import { branchError } from "../src/sessions/model.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { h } from "preact";
import { render } from "preact-render-to-string";
import { TreeRow } from "../src/controls/index.ts";
import { renamedIn } from "../src/files/ops.ts";
import { treeKey } from "../src/app/arrows.ts";
import { tabId } from "../src/app/layout.ts";
import { viewedKey } from "../src/review/viewed.ts";

const s = (name: string, checkout: string, filesTouched: string[], state = "idle") => ({ name, checkout, filesTouched, state }) as unknown as Session;

test("overlap is a file two sessions of one folder both edited", () => {
  const found = shared([
    s("Validate", "/w/a", ["src/submit.ts", "src/address.ts"]),
    s("Filters", "/w/a", ["src/submit.ts"]),
    s("Elsewhere", "/w/b", ["src/submit.ts"]),
    s("Gone", "/w/a", ["src/address.ts"], "exited"),
  ]);
  assert.equal(found.length, 1);
  assert.deepEqual(found[0]!.files, ["src/submit.ts"]);
  assert.equal(sharedText(found[0]!), "Validate and Filters both edited src/submit.ts.");
  assert.equal(sharedText(shared([s("A", "/w", ["x\u202e.ts"]), s("B", "/w", ["x\u202e.ts"])])[0]!), "A and B both edited x\\u{202e}.ts.");
});

test("a worktree's state says whether it is clean and merged", () => {
  assert.equal(stateText({ path: "/w", branch: "main", main: true }), "clean");
  assert.equal(stateText({ path: "/w", branch: "t", dirty: 2 }), "2 changed");
  assert.equal(stateText({ path: "/w", branch: "t", merged: true }), "merged");
});

test("a removed worktree leaves nothing open on it", async () => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await new Promise((r) => setTimeout(r, 30));
  const wt = "/work/orchard-wt/moves";
  app.setCheckout(wt);
  app.open({ kind: "file", path: "a.txt", checkout: wt });
  app.open({ kind: "diff", path: "a.txt", checkout: wt });
  app.open({ kind: "file", path: "a.txt", checkout: "" });
  app.store.set({ reviewCheckout: wt });
  const marks = viewedKey(app.state.projectId ?? "", wt);
  app.storage.setItem(marks, "[]");
  app.checkoutRemoved(wt);
  // Review's marks load with Review, so they are forgotten once that code is in.
  for (let i = 0; i < 200 && app.storage.getItem(marks) !== null; i++) await new Promise((r) => setTimeout(r, 5));
  assert.equal(app.storage.getItem(marks), null, "the removed worktree's viewed marks were kept");
  const tabs = app.state.layout.groups.flatMap((g) => g.tabs);
  assert.deepEqual(tabs.map((t) => ("checkout" in t ? t.checkout : "-")), [""]);
  assert.equal(app.state.checkout, "");
  assert.equal(app.state.reviewCheckout, "");
  app.dispose();
});

test("a renamed file stays open at its new name, and a deleted one closes", async () => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", { "src/a.txt": "a", "src/b.txt": "b", "c.txt": "c" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await new Promise((r) => setTimeout(r, 30));
  app.open({ kind: "file", path: "src/a.txt", checkout: "" });
  app.open({ kind: "conflict", path: "src/b.txt", checkout: "" });
  app.open({ kind: "file", path: "c.txt", checkout: "" });
  const paths = () => app.state.layout.groups.flatMap((g) => g.tabs).map((t) => `${t.kind}:${"path" in t ? t.path : ""}`);
  // A folder renamed: what was in it follows.
  app.pathMoved("", "src", "lib");
  assert.deepEqual(paths().sort(), ["file:c.txt", "file:lib/a.txt"]);
  app.pathMoved("", "c.txt");
  assert.deepEqual(paths(), ["file:lib/a.txt"]);
  // Another checkout's tab of the same path is left alone.
  app.open({ kind: "file", path: "lib/a.txt", checkout: "/wt" });
  app.pathMoved("", "lib/a.txt");
  assert.deepEqual(paths(), ["file:lib/a.txt"]);
  app.dispose();
});

test("the file tree answers the keys other trees do", () => {
  const file = { dir: false, expanded: false };
  const closed = { dir: true, expanded: false };
  const opened = { dir: true, expanded: true };
  assert.equal(treeKey("ArrowDown", file), "next");
  assert.equal(treeKey("ArrowUp", file), "previous");
  assert.equal(treeKey("Home", file), "first");
  assert.equal(treeKey("End", file), "last");
  assert.equal(treeKey("ArrowRight", closed), "expand");
  assert.equal(treeKey("ArrowRight", opened), "next");
  assert.equal(treeKey("ArrowRight", file), undefined);
  assert.equal(treeKey("ArrowLeft", opened), "collapse");
  assert.equal(treeKey("ArrowLeft", closed), "parent");
  assert.equal(treeKey("ArrowLeft", file), "parent");
  assert.equal(treeKey("F2", file), "rename");
  assert.equal(treeKey("Delete", closed), "delete");
  // Enter and Space are the button's own.
  assert.equal(treeKey("Enter", file), undefined);
  // A row names its path, so Left can find the folder it is in.
  assert.match(render(h(TreeRow, { depth: 1, path: "src/a.ts", children: "a.ts" })), /data-path="src\/a.ts"/);
});

test("a worktree of a set is named by the set's folder and its repository, not as the repository itself", () => {
  assert.equal(treeName({ path: "/o-login/libs/shared", repo: "libs/shared" }), "o-login/libs/shared");
  assert.equal(treeName({ path: "C:\\o-login\\API\\", repo: "api" }), "o-login/api");
  // A worktree of one repository made beside it, and the project's own, are named by their folder.
  assert.equal(treeName({ path: "/o/api-login", repo: "api" }), "api-login");
  assert.equal(treeName({ path: "/o-login", repo: "" }), "o-login");
});

test("a new worktree's branch name is checked against every branch", () => {
  const worktrees = [{ path: "/o", branch: "main" }, { path: "/o-wt/x", branch: "moves" }] as Worktree[];
  const taken = takenBranches(worktrees, ["main", "release", "moves"]);
  assert.deepEqual(taken.sort(), ["main", "moves", "release"]);
  assert.match(branchError("release", taken) ?? "", /already exists/);
});

test("a rename keeps the tab where it was, and folders open under their new name", async () => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", { "src/a.txt": "a", "b.txt": "b", "c.txt": "c" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await new Promise((r) => setTimeout(r, 30));
  app.open({ kind: "file", path: "b.txt", checkout: "" });
  app.open({ kind: "file", path: "src/a.txt", checkout: "" });
  app.open({ kind: "file", path: "c.txt", checkout: "" });
  app.split(tabId({ kind: "file", path: "c.txt", checkout: "" }));
  const where = () => app.state.layout.groups.map((g) => g.tabs.map((t) => ("path" in t ? (t.path ?? "") : "")));
  const before = where();
  app.pathMoved("", "src", "lib");
  assert.deepEqual(where(), before.map((g) => g.map((p) => p.replace(/^src\//, "lib/"))));

  const open = renamedIn(new Set(["", "src", "src/deep", "srcx"]), "src", "lib");
  assert.deepEqual([...open].sort(), ["", "lib", "lib/deep", "srcx"]);
  app.dispose();
});

test("removing a worktree says which ignored files go with it, and how much", () => {
  assert.equal(ignoredText({ count: 0, bytes: 0, paths: [] }), "");
  assert.equal(
    ignoredText({ count: 3, bytes: 15, paths: [".env", "build/"] }),
    "It also deletes 3 ignored files, 15 bytes, that git does not keep: .env, build/.",
  );
  assert.equal(
    ignoredText({ count: 20000, bytes: 3 << 20, paths: ["node_modules/", "a‮b"], more: true }),
    "It also deletes more than 20000 ignored files, at least 3.0 MB, that git does not keep, among them: node_modules/, a\\u{202e}b.",
  );
  assert.deepEqual([sizeText(1), sizeText(2048), sizeText(5 * 2 ** 30)], ["1 byte", "2 KB", "5.0 GB"]);
});

test("the remove dialog of a worktree names its ignored files", async (t) => {
  const { mount, settled, until } = await import("./dom.ts");
  const { App } = await import("../src/app/ctx.ts");
  const { Trees } = await import("../src/trees/Trees.tsx");
  const { Dialogs } = await import("../src/app/Overlays.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.worktrees.push({ path: "/work/orchard-wt/moves", branch: "moves", merged: true });
  host.ignored = { count: 2, bytes: 2048, paths: [".env", "build/"] };
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, [h(Trees, {}), h(Dialogs, {})]));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await until(() => view.root.textContent!.includes("moves"));
  const row = [...view.root.querySelectorAll<HTMLElement>("tbody tr")].find((e) => e.textContent!.includes("moves"))!;
  const remove = [...row.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === "Remove...")!;
  await settled(() => remove.click());
  await until(() => view.root.textContent!.includes("ignored files"));
  assert.match(view.root.textContent!, /It also deletes 2 ignored files, 2 KB, that git does not keep: \.env, build\/\./);
});

test("a worktree says how far behind the project's branch it is, and is stale far behind", () => {
  assert.equal(behindText({ path: "/w", branch: "t", behind: 1 }, "main"), "1 commit behind main");
  assert.equal(behindText({ path: "/w", branch: "t", behind: StaleBehind }, "main"), `${StaleBehind} commits behind main, stale`);
  assert.equal(behindText({ path: "/w", branch: "t" }, "main"), "");
  assert.equal(behindText({ path: "/w", branch: "t", behind: 2 }, ""), "2 commits behind the project folder's commit");
  assert.equal(behindText({ path: "/w", branch: "main", main: true, behind: 3 }, "main"), "");
});

async function treesPage(t: { after(f: () => unknown): void }, tree: Worktree, running = false, branches: string[] = []) {
  const { mount, settled, until } = await import("./dom.ts");
  const { App } = await import("../src/app/ctx.ts");
  const { Trees } = await import("../src/trees/Trees.tsx");
  const { Dialogs } = await import("../src/app/Overlays.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.worktrees.push(tree);
  host.branches.push(...branches);
  if (running) host.addSession(p.id, "Moves", { state: "working", checkout: tree.path });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, [h(Trees, {}), h(Dialogs, {})]));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await until(() => view.root.textContent!.includes(tree.branch));
  const row = [...view.root.querySelectorAll<HTMLElement>("tbody tr")].find((e) => e.textContent!.includes(tree.branch))!;
  const button = (root: Element, label: string) => [...root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === label)!;
  return { host, app, view, row, button, settled, until };
}

test("a worktree far behind is marked stale, and one with uncommitted work cannot be rebased", async (t) => {
  const { row, button, until } = await treesPage(t, { path: "/work/orchard-wt/moves", branch: "moves", behind: 25, ahead: 2, dirty: 1 });
  await until(() => !!button(row, "Rebase onto main"));
  assert.match(row.textContent!, /25 commits behind main, stale/);
  const rebase = button(row, "Rebase onto main");
  assert.ok(rebase.disabled || rebase.getAttribute("aria-disabled") === "true", "a rebase over uncommitted work is offered");
});

test("rebasing a worktree a session runs in asks twice, then rebases onto the project's branch", async (t) => {
  const { host, view, row, button, settled, until } = await treesPage(t, { path: "/work/orchard-wt/moves", branch: "moves", behind: 3, ahead: 2 }, true);
  await until(() => !!button(row, "Rebase onto main"));
  await settled(() => button(row, "Rebase onto main").click());
  const dialog = () => view.root.querySelector("[role=dialog]")!;
  assert.match(dialog().textContent!, /A session is running in it/);
  await settled(() => button(dialog(), "Continue...").click());
  await until(() => /while Moves is running/.test(dialog()?.textContent ?? ""));
  assert.equal(host.calls.some((c) => c.method === "vcs.integrate"), false, "the first confirmation rebased");
  await settled(() => button(dialog(), "Rebase anyway").click());
  await until(() => host.calls.some((c) => c.method === "vcs.integrate"));
  const call = host.calls.find((c) => c.method === "vcs.integrate")!;
  assert.deepEqual([call.params.checkout, call.params.branch, call.params.rebase], ["/work/orchard-wt/moves", "main", true]);
});

test("a merged worktree is removed with its branch in one step, or its branch is kept", async (t) => {
  for (const [label, deleted] of [["Remove with branch", true], ["Remove, keep branch", false]] as const) {
    const { host, view, row, button, settled, until } = await treesPage(t, { path: "/work/orchard-wt/moves", branch: "moves", merged: true }, false, ["moves"]);
    // The branch list loads beside the worktrees; the dialog needs it.
    await until(() => host.calls.some((c) => c.method === "vcs.branches"));
    await settled();
    await settled(() => button(row, "Remove...").click());
    const dialog = () => view.root.querySelector("[role=dialog]")!;
    await until(() => /and branch moves, which is merged/.test(dialog()?.textContent ?? ""));
    await settled(() => button(dialog(), label).click());
    await until(() => host.calls.some((c) => c.method === "vcs.worktrees.remove"));
    const call = host.calls.find((c) => c.method === "vcs.worktrees.remove")!;
    assert.equal(!!call.params.deleteBranch, deleted, label);
    assert.equal(host.branches.includes("moves"), !deleted, label);
  }
});

test("a session started after the rebase was first confirmed still gets the second confirmation", async (t) => {
  const { host, app, view, row, button, settled, until } = await treesPage(t, { path: "/work/orchard-wt/moves", branch: "moves", behind: 3, ahead: 2 });
  await until(() => !!button(row, "Rebase onto main"));
  await settled(() => button(row, "Rebase onto main").click());
  const dialog = () => view.root.querySelector("[role=dialog]")!;
  assert.doesNotMatch(dialog().textContent!, /running/);
  const started = host.addSession(app.store.get().projectId!, "Late", { state: "working", checkout: "/work/orchard-wt/moves" });
  app.store.set((st) => ({ sessions: [...(st.sessions ?? []), started] }));
  await settled(() => button(dialog(), "Rebase").click());
  await until(() => /while Late is running/.test(dialog()?.textContent ?? ""));
  assert.equal(host.calls.some((c) => c.method === "vcs.integrate"), false, "rebased without the second confirmation");
});

test("the merge order says which branch merges cleanly now and which would need a rebase after it", () => {
  const name = (p: string) => p.split("/").pop()!;
  assert.equal(orderText(undefined, name, "main"), "");
  assert.equal(orderText({ path: "/w/late", clean: false }, name, "main"), "conflicts with main: rebase it first");
  assert.equal(orderText({ path: "/w/calm", clean: true }, name, "main"), "merges cleanly now");
  assert.equal(
    orderText({ path: "/w/alpha", clean: true, breaks: [{ path: "/w/beta", files: ["shared.txt"] }, { path: "/w/gamma", files: ["a", "b"] }] }, name, "main"),
    "merges cleanly now; then beta (shared.txt), gamma (2 files) need a rebase",
  );
  // A project folder on no branch is compared at its commit; a file's name can hold any character.
  assert.equal(orderText({ path: "/w/late", clean: false }, name, ""), "conflicts with the project folder's commit: rebase it first");
  assert.equal(
    orderText({ path: "/w/alpha", clean: true, breaks: [{ path: "/w/beta", files: ["a\u202eb.txt"] }] }, name, "main"),
    "merges cleanly now; then beta (a\\u{202e}b.txt) needs a rebase",
  );
  assert.deepEqual(
    landFirst([
      { path: "/w/alpha", clean: true, breaks: [{ path: "/w/beta", files: ["x"] }] },
      { path: "/w/calm", clean: true },
      { path: "/w/late", clean: false },
    ]),
    ["/w/calm"],
  );
});

test("the Worktrees page shows each branch's place in the merge order", async (t) => {
  const { host, view, until } = await treesPage(t, { path: "/work/orchard-wt/alpha", branch: "alpha" });
  host.worktrees.push({ path: "/work/orchard-wt/beta", branch: "beta" });
  host.order = [
    { path: "/work/orchard-wt/alpha", clean: true, breaks: [{ path: "/work/orchard-wt/beta", files: ["shared.txt"] }] },
    { path: "/work/orchard-wt/beta", clean: true },
  ];
  // The list is read again on a git change, as the forecast store does.
  host.emit("vcs.changed", { projectId: host.projects[0]!.id });
  await until(() => view.root.textContent!.includes("then beta (shared.txt) needs a rebase"));
  assert.match(view.root.textContent!, /Can land first, breaking no other branch: beta\./);
});
