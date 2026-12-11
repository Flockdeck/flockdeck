// A project folder that holds several git repositories: git works on the one
// picked, or the one that holds the file open, and each feature names it.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { ChangesTool } from "../src/changes/Changes.tsx";
import { NewWorktree } from "../src/trees/NewWorktree.tsx";
import { NewSession } from "../src/sessions/new/NewSession.tsx";
import { Review } from "../src/phone/review/Review.tsx";
import { treeActions } from "../src/trees/actions.ts";
import { loadScriptOffers } from "../src/runs/scripts.ts";
import { gitFile, projectFile, repoFolder, repoOfPath, severalRepos } from "../src/repos/repos.ts";
import type { Repo, WorktreeList } from "../../proto/ts/proto.ts";
import { fakeDesk } from "./fakedesk.ts";
import { button, mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const repos: Repo[] = [
  { path: "api", branch: "main" },
  { path: "libs/shared", branch: "topic" },
  { path: "web", branch: "main" },
];
const change = (path: string) => ({ path, index: ".", worktree: "M", conflict: false });

/** A window on /o, a folder that holds the repositories above and a loose notes.md. */
async function folderOfRepos() {
  const x = await fakeDesk();
  x.host.repos = repos;
  x.host.repoChanges.set("/o/api", [change("main.go")]);
  x.host.repoChanges.set("/o/web", [change("app.ts"), change("index.html")]);
  await x.app.loadRepos(x.p.id);
  await x.app.refreshStatus();
  return x;
}

const statusCalls = (x: Awaited<ReturnType<typeof fakeDesk>>) => x.host.calls.filter((c) => c.method === "vcs.status").map((c) => (c.params as { checkout: string }).checkout);

test("a repository's folder and the paths in it are found from the project folder's", () => {
  assert.ok(severalRepos(repos));
  assert.ok(!severalRepos([{ path: "", branch: "main" }]));
  assert.ok(!severalRepos([]));
  assert.equal(repoFolder("/o", "libs/shared"), "/o/libs/shared");
  assert.equal(repoFolder("C:\\code\\", "libs/shared"), "C:\\code\\libs\\shared");
  assert.equal(repoOfPath(repos, "libs/shared/x/y.ts")?.path, "libs/shared");
  assert.equal(repoOfPath(repos, "libs/other.ts"), undefined);
  assert.equal(repoOfPath(repos, "webapp/a.ts"), undefined, "a folder that only starts with a repository's name");
  assert.deepEqual(gitFile(repos, "/o", "", "api/src/a.go"), { checkout: "/o/api", path: "src/a.go" });
  assert.equal(gitFile(repos, "/o", "", "notes.md"), undefined);
  assert.deepEqual(gitFile(repos, "/o", "/w/topic", "src/a.go"), { checkout: "/w/topic", path: "src/a.go" }, "a worktree is its own checkout");
  assert.deepEqual(gitFile([{ path: "", branch: "main" }], "/o", "", "a.go"), { checkout: "", path: "a.go" });
  assert.deepEqual(projectFile(repos, "/o", "/o/api", "src/a.go"), { checkout: "", path: "api/src/a.go" });
  assert.deepEqual(projectFile(repos, "/o", "/w/topic", "src/a.go"), { checkout: "/w/topic", path: "src/a.go" });
});

test("a project that is one repository reads git at its folder and offers no repository to pick", { timeout: 20000 }, async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  x.host.changes.set(x.p.id, [change("a.txt")]);
  await x.app.loadRepos(x.p.id);
  await x.app.refreshStatus();
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  assert.equal(x.app.gitCheckout(), "");
  assert.ok(statusCalls(x).every((c) => c === ""));
  assert.equal(view.root.querySelector("select[aria-label=Repository]"), null);
});

test("Changes shows the repository picked, and a commit goes to it", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("select[aria-label=Repository]"));
  const picker = view.root.querySelector<HTMLSelectElement>("select[aria-label=Repository]")!;
  assert.deepEqual([...picker.options].map((o) => o.textContent), ["api · main", "libs/shared · topic", "web · main"]);
  // The first is picked until another is.
  assert.equal(statusCalls(x).at(-1), "/o/api");
  assert.match(view.root.textContent ?? "", /main\.go/);
  assert.doesNotMatch(view.root.textContent ?? "", /This folder is not a git repository/);

  await settled(() => {
    picker.value = "web";
    picker.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await until(() => /app\.ts/.test(view.root.textContent ?? ""));
  assert.equal(x.app.gitCheckout(), "/o/web");
  assert.doesNotMatch(view.root.textContent ?? "", /main\.go/);

  x.app.store.set({ commitMessage: "Build the app" });
  await settled();
  await settled(() => button(view.root, "Commit 2").click());
  const commit = x.host.calls.filter((c) => c.method === "vcs.commit").at(-1)!.params as { checkout: string; paths: string[] };
  assert.equal(commit.checkout, "/o/web");
  assert.deepEqual(commit.paths, ["app.ts", "index.html"]);
  assert.deepEqual(x.host.repoChanges.get("/o/api"), [change("main.go")], "another repository's changes stay");
});

test("a folder of repositories is not called one that is not a repository while they are read", { timeout: 20000 }, async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  x.host.repos = repos;
  x.app.store.set({ repos: undefined, status: "nogit" });
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  assert.doesNotMatch(view.root.textContent ?? "", /not a git repository/);
  x.app.store.set({ repos: [] });
  await settled();
  assert.match(view.root.textContent ?? "", /This folder is not a git repository/);
});

test("git follows the file opened into its repository, but not while a commit is being written", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  x.app.open({ kind: "file", checkout: "", path: "web/app.ts" });
  assert.equal(x.app.state.repo, "web");
  x.app.open({ kind: "file", checkout: "", path: "notes.md" });
  assert.equal(x.app.state.repo, "web", "a file in no repository leaves it");
  x.app.store.set({ commitMessage: "Half written" });
  x.app.open({ kind: "file", checkout: "", path: "api/main.go" });
  assert.equal(x.app.state.repo, "web");
  assert.equal(x.app.state.commitMessage, "Half written");
});

test("a file opened from a repository's own folder is the project folder's file", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  x.app.open({ kind: "file", checkout: "/o/api", path: "main.go" });
  const tab = x.app.activeTab();
  assert.deepEqual(tab && tab.kind === "file" && { checkout: tab.checkout, path: tab.path }, { checkout: "", path: "api/main.go" });
});

test("a git view of a file opens in the repository that holds it", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  assert.deepEqual(x.app.gitTab({ kind: "gitLog", checkout: "", path: "web/src/app.ts" }), { kind: "gitLog", checkout: "/o/web", path: "src/app.ts" });
  assert.deepEqual(x.app.gitTab({ kind: "gitLog", checkout: "", path: "web", folder: true }), { kind: "gitLog", checkout: "/o/web" });
  assert.deepEqual(x.app.gitTab({ kind: "lineHistory", checkout: "", path: "api/main.go", start: 1, end: 2 }), { kind: "lineHistory", checkout: "/o/api", path: "main.go", start: 1, end: 2 });
  assert.deepEqual(x.app.gitTab({ kind: "compareRef", checkout: "", path: "libs/shared/x.ts" }), { kind: "compareRef", checkout: "/o/libs/shared", path: "x.ts" });
  assert.deepEqual(x.app.gitTab({ kind: "diff", checkout: "", path: "notes.md" }), { kind: "diff", checkout: "", path: "notes.md" });
  // The log of the whole folder is the picked repository's.
  x.app.setRepo("libs/shared");
  assert.deepEqual(x.app.gitTab({ kind: "gitLog", checkout: "" }), { kind: "gitLog", checkout: "/o/libs/shared" });
  assert.deepEqual(x.app.gitTab({ kind: "stashes", checkout: "" }), { kind: "stashes", checkout: "/o/libs/shared" });
  // Local history is the project folder's.
  assert.deepEqual(x.app.gitTab({ kind: "history", checkout: "", path: "api/main.go" }), { kind: "history", checkout: "", path: "api/main.go" });
  assert.deepEqual(x.app.gitFile("", "web/app.ts"), { checkout: "/o/web", path: "app.ts" });
});

test("the worktree forecast reads each repository's trees and joins them", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  x.host.worktrees = [
    { path: "/o/api", branch: "main", main: true, repo: "api" },
    { path: "/o/api-topic", branch: "topic", repo: "api", behind: 2, ahead: 1 },
    { path: "/o/web", branch: "main", main: true, repo: "web" },
  ];
  await x.app.forecast.load(x.p.id);
  const asked = x.host.calls.filter((c) => c.method === "vcs.worktrees.list").slice(-3).map((c) => (c.params as { repo?: string }).repo);
  assert.deepEqual(asked, ["api", "libs/shared", "web"]);
  const list = x.app.forecast.store.get().list!;
  assert.deepEqual(list.worktrees.map((w) => w.path), ["/o/api", "/o/api-topic", "/o/web"]);

  // A tree is rebased onto its own repository's branch, and removed from it.
  const act = treeActions(x.app, { projectId: x.p.id, list, branches: [], sessions: [], fail: () => {} });
  const topic = list.worktrees[1]!;
  assert.equal(act.onto(topic), "main");
  assert.ok(act.rebases(topic));
  assert.equal(act.checkoutOf(list.worktrees[0]!), "/o/api", "a repository's own checkout is named by its folder");
  await act.remove(topic);
  const ignored = x.host.calls.filter((c) => c.method === "vcs.worktrees.ignored").at(-1)!.params as { repo?: string };
  assert.equal(ignored.repo, "api");
});

test("New worktree asks which repository, at first the one of the file open", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  x.app.open({ kind: "file", checkout: "", path: "web/app.ts" });
  const list: WorktreeList = { worktrees: [], overlaps: [], order: [] };
  const act = treeActions(x.app, { projectId: x.p.id, list, branches: [], sessions: [], fail: () => {} });
  const view = await mount(h(App.Provider, { value: x.app }, h(NewWorktree, { act })));
  t.after(() => view.unmount());
  const picker = view.root.querySelector<HTMLSelectElement>("select")!;
  assert.equal(picker.value, "web");
  const name = view.root.querySelector<HTMLInputElement>("input[aria-label='New branch name']")!;
  await settled(() => {
    name.value = "feature";
    name.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await settled(() => button(view.root, "Create worktree").click());
  await until(() => x.host.calls.some((c) => c.method === "vcs.worktrees.create"));
  const made = x.host.calls.find((c) => c.method === "vcs.worktrees.create")!.params as { repo?: string; branch: string };
  assert.deepEqual({ repo: made.repo, branch: made.branch }, { repo: "web", branch: "feature" });
});

test("a session started in a new worktree is started in the repository chosen", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  x.app.setRepo("api");
  await x.app.refreshStatus();
  const view = await mount(h(App.Provider, { value: x.app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("select"));
  const picker = [...view.root.querySelectorAll<HTMLSelectElement>("select")].find((s) => [...s.options].some((o) => o.value === "libs/shared"))!;
  assert.equal(picker.value, "api");
  await settled(() => {
    picker.value = "libs/shared";
    picker.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await settled(() => button(view.root, "Start session").click());
  await until(() => x.host.calls.some((c) => c.method === "sessions.start"));
  const started = x.host.calls.find((c) => c.method === "sessions.start")!.params as { repo?: string; checkout: string; newBranch?: string };
  assert.equal(started.repo, "libs/shared");
  assert.equal(started.checkout, "");
  assert.ok(started.newBranch);
  const branches = x.host.calls.filter((c) => c.method === "vcs.branches").at(-1)!.params as { repo?: string };
  assert.equal(branches.repo, "libs/shared", "the new branch is checked against that repository's");
});

test("the phone's Review lists the picked repository's changes and offers the others", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  const view = await mount(h(App.Provider, { value: x.app }, h(Review, { onOpen: () => {} })));
  t.after(() => view.unmount());
  await until(() => /main\.go/.test(view.root.textContent ?? ""));
  assert.ok(view.root.querySelector("select[aria-label=Repository]"));
  // The diffs are read once the status Review asks for is in.
  await until(() => x.host.calls.some((c) => c.method === "vcs.diff"));
  const diffs = x.host.calls.filter((c) => c.method === "vcs.diff").map((c) => (c.params as { checkout: string }).checkout);
  assert.ok(diffs.length > 0 && diffs.every((c) => c === "/o/api"));
});

test("each repository's package.json scripts are offered to run in its folder", async () => {
  const x = await fakeDesk();
  try {
    x.host.addProject("many", "/m", {
      "api/package.json": JSON.stringify({ scripts: { build: "tsc" } }),
      "web/package.json": JSON.stringify({ scripts: { build: "vite build" } }),
    });
    const id = x.host.projects.find((p) => p.root === "/m")!.id;
    const offers = await loadScriptOffers(x.t, { projectId: id, checkout: "" }, [{ id: "r", name: "build", command: "npm run build", folder: "web" }], ["api", "web", "missing"]);
    // web's is a configuration already; a folder with no package.json offers none.
    assert.deepEqual(
      offers.map((o) => [o.name, o.command, o.folder]),
      [["build (api)", "npm run build", "api"]],
    );
  } finally {
    x.done();
  }
});
