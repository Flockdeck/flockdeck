// A project folder that holds several git repositories: git works on the one
// picked, or the one that holds the file open, and each feature names it.
import { button, mount, settled, until, window } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { ChangesTool } from "../src/changes/Changes.tsx";
import { EditorArea } from "../src/app/EditorArea.tsx";
import { DiffTab } from "../src/changes/DiffTab.tsx";
import { NewWorktree } from "../src/trees/NewWorktree.tsx";
import { NewSession } from "../src/sessions/new/NewSession.tsx";
import { Start } from "../src/phone/start/Start.tsx";
import { Review } from "../src/phone/review/Review.tsx";
import { ReviewTool } from "../src/review/Review.tsx";
import { treeActions } from "../src/trees/actions.ts";
import { loadScriptOffers } from "../src/runs/scripts.ts";
import { gitFile, projectFile, repoFolder, repoOfPath, severalRepos } from "../src/repos/repos.ts";
import type { Repo, StatusResult, WorktreeList } from "../../proto/ts/proto.ts";
import { createStore } from "../src/app/store.ts";
import { RepoReads, repoChanges, type RepoReadsState, type RepoReadsWindow } from "../src/repos/reads.ts";
import { fakeDesk } from "./fakedesk.ts";
import { holdNext } from "./hold.ts";
import { useState } from "preact/hooks";
import { useSetChoice, type RepoChoice, type SetChoice } from "../src/repos/RepoChoice.tsx";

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
  assert.ok(view.root.querySelector("select[aria-label=Repository]") === null);
});

const checksAt = (x: Awaited<ReturnType<typeof fakeDesk>>) => x.host.calls.filter((c) => c.method === "checks.get").map((c) => (c.params as { checkout: string }).checkout);

test("the Review pane shows the repository picked, and in a project that is one repository the project folder as before", { timeout: 20000 }, async (t) => {
  const one = await fakeDesk();
  t.after(one.done);
  const single = await mount(h(App.Provider, { value: one.app }, h(ReviewTool, {})));
  t.after(() => single.unmount());
  await until(() => checksAt(one).length > 0);
  assert.deepEqual([...new Set(checksAt(one))], [""]);

  const x = await folderOfRepos();
  t.after(x.done);
  const view = await mount(h(App.Provider, { value: x.app }, h(ReviewTool, {})));
  t.after(() => view.unmount());
  await until(() => checksAt(x).includes("/o/api"));
  assert.ok(!checksAt(x).includes(""), "the folder of repositories is not read as one");
  await settled(() => x.app.setRepo("web"));
  await until(() => checksAt(x).at(-1) === "/o/web");
  // Review opened on a checkout shows that one.
  await settled(() => x.app.store.set({ reviewCheckout: "/o/api" }));
  await until(() => checksAt(x).at(-1) === "/o/api");
});

test("Changes shows one repository picked from its list, and a commit goes to it", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("select[aria-label=Repository]"));
  const picker = view.root.querySelector<HTMLSelectElement>("select[aria-label=Repository]")!;
  assert.deepEqual([...picker.options].map((o) => o.textContent), ["All repositories", "api · main", "libs/shared · topic", "web · main"]);
  assert.equal(picker.value, "", "every repository is shown at first");
  assert.doesNotMatch(view.root.textContent ?? "", /This folder is not a git repository/);

  await settled(() => {
    picker.value = "web";
    picker.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await until(() => /app\.ts/.test(view.root.textContent ?? "") && !/main\.go/.test(view.root.textContent ?? ""));
  assert.equal(x.app.gitCheckout(), "/o/web");
  // The file opened does not move a repository picked by hand.
  x.app.open({ kind: "file", checkout: "", path: "api/main.go" });
  assert.equal(x.app.state.repo, "web");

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

// The repository changes while the last one's branches are on their way:
// those must not land after the new repository's and name its branch.
test("on the phone, the branches of a repository picked before are not the ones a new branch is named from", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  x.app.setRepo("api");
  await x.app.refreshStatus();
  x.host.branches = ["main", "session-1"];
  const release = holdNext(x.app.transport, "vcs.branches");
  const view = await mount(h(App.Provider, { value: x.app }, h(Start, { onStarted: () => {} })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("select"));
  x.host.branches = ["main"];
  const picker = [...view.root.querySelectorAll<HTMLSelectElement>("select")].find((s) => [...s.options].some((o) => o.value === "libs/shared"))!;
  await settled(() => {
    picker.value = "libs/shared";
    picker.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  const branch = () => {
    const label = [...view.root.querySelectorAll("label")].find((l) => l.textContent?.trim() === "Branch");
    return label && view.root.querySelector<HTMLInputElement>(`[id="${label.htmlFor}"]`)?.value;
  };
  await until(() => branch() === "session-1");
  await settled(() => release());
  await settled();
  assert.equal(branch(), "session-1");
});

for (const where of ["desk", "phone"] as const) {
  test(`on the ${where}, a session ticked to work in other repositories too is started in a worktree set of them`, { timeout: 20000 }, async (t) => {
    const x = await folderOfRepos();
    t.after(x.done);
    x.app.setRepo("api");
    await x.app.refreshStatus();
    const form = where === "desk" ? h(NewSession, { checkout: undefined }) : h(Start, { onStarted: () => {} });
    const view = await mount(h(App.Provider, { value: x.app }, form));
    t.after(() => view.unmount());
    const group = () => view.root.querySelector("[role=group][aria-label='Also work in']");
    await until(() => !!group());
    const box = (repo: string) => [...group()!.querySelectorAll("label")].find((l) => l.textContent?.startsWith(repo))!.querySelector("input")!;
    assert.deepEqual([...group()!.querySelectorAll("label")].map((l) => l.textContent), ["libs/shared \u00b7 topic", "web \u00b7 main"], "the one chosen is not offered again");
    await settled(() => box("web").click());
    await settled(() => box("libs/shared").click());
    await settled(() => box("libs/shared").click());
    await settled(() => button(view.root, "Start session").click());
    await until(() => x.host.calls.some((c) => c.method === "sessions.start"));
    const started = x.host.calls.find((c) => c.method === "sessions.start")!.params as { repo?: string; repos?: string[]; newBranch?: string };
    assert.deepEqual({ repo: started.repo, repos: started.repos }, { repo: undefined, repos: ["api", "web"] });
    assert.ok(started.newBranch);
  });
}

test("the phone's Review groups every repository's changes and commits to each", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  const view = await mount(h(App.Provider, { value: x.app }, h(Review, { onOpen: () => {} })));
  t.after(() => view.unmount());
  await until(() => /main\.go/.test(view.root.textContent ?? "") && /app\.ts/.test(view.root.textContent ?? ""));
  assert.ok(view.root.querySelector("select[aria-label=Repository]"));
  assert.deepEqual([...view.root.querySelectorAll("section.repo-group")].map((g) => g.getAttribute("aria-label")).sort(), ["api", "libs/shared", "web"]);
  // A diff is read when it is opened, not for every change.
  assert.equal(x.host.calls.filter((c) => c.method === "vcs.diff").length, 0);
  x.app.store.set({ commitMessage: "Everything" });
  await settled();
  await settled(() => button(view.root, "Commit to 2 repositories").click());
  await until(() => x.host.calls.filter((c) => c.method === "vcs.commit").length === 2);
  // Picking one repository shows it as before.
  x.app.setChangesRepo("api");
  await until(() => /No changes in main/.test(view.root.textContent ?? "") && !view.root.querySelector("section.repo-group"));
});

test("a diff the phone cannot read says so, not that it is still reading", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  x.host.failing.add("vcs.diff");
  const view = await mount(h(App.Provider, { value: x.app }, h(Review, { onOpen: () => {} })));
  t.after(() => view.unmount());
  await until(() => /main\.go/.test(view.root.textContent ?? ""));
  const open = [...view.root.querySelectorAll(".phone-change button")].find((b) => /main\.go/.test(b.textContent ?? "")) as HTMLButtonElement;
  await settled(() => open.click());
  await until(() => x.host.calls.some((c) => c.method === "vcs.diff"));
  await until(() => /could not be read/.test(view.root.querySelector(".phone-diff")?.textContent ?? ""));
  assert.match(view.root.querySelector(".phone-diff")!.textContent!, /busy/);
  assert.ok(!/Reading/.test(view.root.querySelector(".phone-diff")!.textContent!));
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

const statusOrder = (x: Awaited<ReturnType<typeof fakeDesk>>, from: number) =>
  x.host.calls.slice(from).filter((c) => c.method === "vcs.status").map((c) => (c.params as { checkout: string }).checkout);

test("every repository's changes are grouped, git's own repository read first, and a commit makes one in each", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  x.app.setRepo("web");
  const from = x.host.calls.length;
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll("section.repo-group").length === 3 && /main\.go/.test(view.root.textContent ?? ""));
  assert.equal(statusOrder(x, from)[0], "/o/web", "the repository git works on is read first");
  const groups = [...view.root.querySelectorAll("section.repo-group")].map((g) => g.getAttribute("aria-label"));
  assert.equal(groups[0], "web");
  assert.match(view.root.textContent ?? "", /libs\/shared.*topic, up to date/s);
  assert.match(view.root.textContent ?? "", /No changes/);

  // Unchecking a file leaves it out of its repository's commit.
  const box = [...view.root.querySelectorAll("label.check")].find((l) => l.textContent === "index.html")!.querySelector("input")!;
  await settled(() => box.click());
  x.app.store.set({ commitMessage: "One message" });
  await settled();
  await settled(() => button(view.root, "Commit to 2 repositories").click());
  await until(() => x.app.state.commitMessage === "");
  const commits = x.host.calls.filter((c) => c.method === "vcs.commit").map((c) => c.params as { checkout: string; paths: string[]; message: string });
  assert.deepEqual(commits.map((c) => [c.checkout, c.paths, c.message]), [
    ["/o/web", ["app.ts"], "One message"],
    ["/o/api", ["main.go"], "One message"],
  ]);
  assert.deepEqual(x.host.repoChanges.get("/o/web"), [change("index.html")]);

  // Push goes to each repository with commits to push, and no other.
  x.host.repoAhead.delete("/o/api");
  x.app.repoReads.changed("api");
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent?.trim() === "Push 1 repository") && !/Reading/.test(view.root.textContent ?? ""));
  await settled(() => button(view.root, "Push 1 repository").click());
  await until(() => x.host.calls.some((c) => c.method === "vcs.push"));
  assert.deepEqual(x.host.calls.filter((c) => c.method === "vcs.push").map((c) => (c.params as { checkout: string }).checkout), ["/o/web"]);
});

test("a change in one repository reads only it again, and a closed group is read once opened", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  await until(() => Object.values(x.app.state.repoStatus).filter((r) => r.status).length === 3);
  let from = x.host.calls.length;
  x.host.emit("files.changed", { projectId: x.p.id, checkout: "", paths: ["web/app.ts", "notes.md"] });
  await until(() => statusOrder(x, from).length > 0);
  await settled();
  assert.deepEqual(statusOrder(x, from), ["/o/web"]);
  from = x.host.calls.length;
  x.host.emit("vcs.changed", { projectId: x.p.id, repo: "api", checkout: "/o/api" });
  await until(() => statusOrder(x, from).length > 0);
  assert.deepEqual(statusOrder(x, from), ["/o/api"]);

  x.app.toggleRepo("libs/shared");
  from = x.host.calls.length;
  x.host.emit("files.changed", { projectId: x.p.id, checkout: "", paths: ["libs/shared/x.ts"] });
  await settled();
  assert.deepEqual(statusOrder(x, from), [], "a closed group waits");
  await settled(() => x.app.toggleRepo("libs/shared"));
  await until(() => statusOrder(x, from).length > 0);
  assert.deepEqual(statusOrder(x, from), ["/o/libs/shared"]);
});

test("with ten repositories at 470 ms a status, the first group shows after one read and a change reads one again", { timeout: 60000 }, async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  x.host.repos = Array.from({ length: 10 }, (_, i) => ({ path: `repo${i}`, branch: "main" }));
  for (let i = 0; i < 10; i++) x.host.repoChanges.set(`/o/repo${i}`, [change(`f${i}.ts`)]);
  await x.app.loadRepos(x.p.id);
  x.host.took.set("vcs.status", 470);
  const start = performance.now();
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  await until(() => /f\d\.ts/.test(view.root.textContent ?? ""), 20000);
  const first = performance.now() - start;
  await until(() => Object.values(x.app.state.repoStatus).filter((r) => r.status).length === 10, 20000);
  const all = performance.now() - start;
  const from = x.host.calls.length;
  const again = performance.now();
  x.host.emit("files.changed", { projectId: x.p.id, checkout: "", paths: ["repo7/f7.ts"] });
  await until(() => !x.app.state.repoStatus["repo7"]!.reading && statusOrder(x, from).length === 1 && !x.app.state.repoStatus["repo7"]!.stale, 20000);
  const refresh = performance.now() - again;
  console.log(`PERF ten repositories at 470 ms a status: first group ${Math.round(first)} ms, all ten ${Math.round(all)} ms, a change in one read again in ${Math.round(refresh)} ms with ${statusOrder(x, from).length} status read`);
  assert.ok(first < 1500, `first group after ${first} ms`);
  assert.ok(all < 10 * 470, `all ten after ${all} ms`);
  assert.equal(statusOrder(x, from).length, 1);
});

test("a repository whose status could not be read is read again when Changes is shown again or its group is opened", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  x.host.failing.add("vcs.status");
  const first = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  await until(() => repos.every((r) => x.app.state.repoStatus[r.path]?.error !== undefined && !x.app.state.repoStatus[r.path]?.reading));
  await first.unmount();
  x.host.failing.delete("vcs.status");
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  await until(() => /main\.go/.test(view.root.textContent ?? "") && /app\.ts/.test(view.root.textContent ?? ""));

  x.host.failing.add("vcs.status");
  x.app.repoReads.changed("api");
  await until(() => x.app.state.repoStatus["api"]?.error !== undefined && !x.app.state.repoStatus["api"]?.reading);
  x.host.failing.delete("vcs.status");
  x.app.toggleRepo("api");
  const from = x.host.calls.length;
  x.app.toggleRepo("api");
  await until(() => statusOrder(x, from).length > 0);
  assert.deepEqual(statusOrder(x, from), ["/o/api"]);
});

test("a repository picked in Changes that is taken away leaves every repository shown, and one that comes back is read again", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  await until(() => Object.values(x.app.state.repoStatus).filter((r) => r.status).length === 3);
  x.app.setChangesRepo("web");
  await until(() => !view.root.querySelector("section.repo-group") && /app\.ts/.test(view.root.textContent ?? ""));

  x.host.repos = repos.filter((r) => r.path !== "web");
  x.host.emit("vcs.repos", { projectId: x.p.id });
  await until(() => view.root.querySelectorAll("section.repo-group").length === 2);
  assert.equal(x.app.state.changesRepo, undefined);
  assert.equal(view.root.querySelector<HTMLSelectElement>("select[aria-label=Repository]")!.value, "");
  assert.doesNotMatch(view.root.textContent ?? "", /app\.ts/);

  // Cloned again with other changes: what was read before it went is not shown.
  x.host.repoChanges.set("/o/web", [change("fresh.ts")]);
  x.host.repos = repos;
  x.host.emit("vcs.repos", { projectId: x.p.id });
  await until(() => /fresh\.ts/.test(view.root.textContent ?? ""));
  assert.doesNotMatch(view.root.textContent ?? "", /app\.ts/);
});

test("a repository changed again while it is read shows a status read after the change, whichever answer comes first", async () => {
  const store = createStore<RepoReadsState>({ projectId: "p", repos: [{ path: "api", branch: "main" }], repo: "", repoStatus: {}, collapsedRepos: new Set() });
  // Each read answers with its number, the newest of those waiting first.
  const waiting: { n: number; answer: (s: StatusResult) => void }[] = [];
  let made = 0;
  const reads = new RepoReads({
    store,
    transport: { call: () => new Promise<StatusResult>((answer) => waiting.push({ n: ++made, answer })) },
    root: () => "/o",
    shown: () => true,
    read: () => {},
  });
  const status = (path: string): StatusResult => ({ checkout: { path: "/o/api", branch: "main", projectId: "p", dirty: true, ahead: 0, behind: 0 }, head: "h", changes: [change(path)] });
  reads.all();
  reads.changed("api");
  for (let i = 0; i < 20 && (waiting.length > 0 || store.get().repoStatus["api"]?.reading); i++) {
    const next = waiting.pop();
    next?.answer(status(`read${next.n}.ts`));
    await new Promise((r) => setTimeout(r, 0));
  }
  assert.ok(made >= 2, "the change is read again");
  assert.deepEqual(store.get().repoStatus["api"]?.status?.changes.map((c) => c.path), [`read${made}.ts`]);
});

test("one status read of a repository runs at a time, and a change during it reads the repository again after", async () => {
  const replies: Array<(s: StatusResult) => void> = [];
  const store = createStore<RepoReadsState>({ projectId: "p", repos, repo: "api", repoStatus: {}, collapsedRepos: new Set() });
  const call = () => new Promise<StatusResult>((resolve) => replies.push(resolve));
  const reads = new RepoReads({ store, transport: { call } as RepoReadsWindow["transport"], root: () => "/o", shown: () => true, read: () => {} });
  const status = (path: string): StatusResult => ({ checkout: { path: "/o/api", branch: "main", projectId: "p", dirty: true, ahead: 0, behind: 0 }, head: "h", changes: [change(path)] });
  reads.read("api");
  reads.changed("api");
  assert.equal(replies.length, 1, "a second read of the same repository started before the first was answered, and could be answered first");
  replies[0]!(status("before.go"));
  await until(() => replies.length === 2);
  replies[1]!(status("after.go"));
  await until(() => !store.get().repoStatus["api"]!.reading);
  assert.deepEqual(store.get().repoStatus["api"]!.status!.changes.map((c) => c.path), ["after.go"]);
  assert.ok(!store.get().repoStatus["api"]!.stale);
});

test("a commit or a push reads its repository again even when its group is closed", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  x.host.repoAhead.set("/o/api", 1);
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  await until(() => Object.values(x.app.state.repoStatus).filter((r) => r.status && !r.reading).length === 3);
  x.app.toggleRepo("api");
  x.app.store.set({ commitMessage: "Both" });
  await x.app.commitAll(repoChanges(x.app.repoReads.order(), x.app.state.repoStatus));
  await until(() => !x.app.state.repoStatus["api"]!.reading);
  assert.deepEqual(x.app.state.repoStatus["api"]!.status!.changes, [], "the closed group still lists what was committed, and a second Commit would send it again");

  await until(() => x.app.reposTo("push").includes("api"));
  await x.app.gitAll("push");
  await until(() => !x.app.state.repoStatus["api"]!.reading);
  assert.ok(!x.app.reposTo("push").includes("api"), "a closed repository just pushed is still counted as one to push");
});

test("a commit that fails in one repository says which repositories it went to, and keeps the message for the rest", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  await until(() => Object.values(x.app.state.repoStatus).filter((r) => r.status && !r.reading).length === 3);
  // web goes from the folder after it was read, so its commit is refused.
  x.host.repos = repos.filter((r) => r.path !== "web");
  x.app.store.set({ commitMessage: "Both" });
  await x.app.commitAll(repoChanges(x.app.repoReads.order(), x.app.state.repoStatus));
  assert.equal(x.host.calls.filter((c) => c.method === "vcs.commit").length, 2);
  assert.equal(x.app.state.commitMessage, "Both");
  assert.equal(x.app.state.gitError, "Committed to api.\nweb: This folder is not a git repository");
  // A failure git's words place is said in plain words above them.
  x.app.store.set({ gitError: "fatal: You are not currently on a branch." });
  await until(() => /^This checkout is on a commit, not a branch\./.test(view.root.querySelector("[role=alert] p")?.textContent ?? ""));
  assert.ok(view.root.querySelector("[role=alert] pre")?.textContent === "fatal: You are not currently on a branch.");
});

test("a diff of a repository's file takes its sides from that repository's status, not from the one git works on", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  x.host.repoChanges.set("/o/api", [{ path: "README.md", index: "M", worktree: ".", conflict: false }]);
  x.host.repoChanges.set("/o/web", [{ path: "README.md", index: ".", worktree: "M", conflict: false }]);
  x.app.setRepo("web");
  const stop = x.app.showAllRepos();
  t.after(stop);
  await until(() => Object.values(x.app.state.repoStatus).filter((r) => r.status && !r.reading).length === 3);
  await x.app.refreshStatus();
  const from = x.host.calls.length;
  const view = await mount(h(App.Provider, { value: x.app }, h(DiffTab, { tab: { kind: "diff", path: "README.md", checkout: "/o/api" } })));
  t.after(() => view.unmount());
  await until(() => x.host.calls.slice(from).some((c) => c.method === "vcs.diff"));
  const asked = x.host.calls.slice(from).filter((c) => c.method === "vcs.diff").at(-1)!.params as { checkout: string; staged: boolean; unstaged: boolean };
  assert.deepEqual([asked.checkout, asked.staged, asked.unstaged], ["/o/api", true, false], "api's README.md has only staged changes");
});

test("with Changes closed, a change in the repository git works on still reads its status again", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  x.app.setRepo("web");
  await x.app.refreshStatus();
  x.host.repoChanges.set("/o/web", []);
  x.host.emit("vcs.changed", { projectId: x.p.id, repo: "web", checkout: "/o/web" });
  await until(() => typeof x.app.state.status === "object" && x.app.state.status.changes.length === 0, 5000);
});

test("grouped Push counts a new branch's commits, says it is new, and publishes it with the rest", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  x.host.repoAhead.set("/o/web", 1);
  x.host.repoAhead.set("/o/api", 2);
  x.host.repoNewBranch.add("/o/api");
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  await until(() => Object.values(x.app.state.repoStatus).filter((r) => r.status && !r.reading).length === 3);
  const line = (repo: string) => view.root.querySelector(`section.repo-group[aria-label="${repo}"] .list-line`)?.textContent;
  assert.equal(line("api"), "main, new branch, 2 ahead, 1 change");
  assert.equal(line("web"), "main, 1 ahead, 2 changes");
  await settled(() => button(view.root, "Push 2 repositories").click());
  await until(() => x.host.calls.filter((c) => c.method === "vcs.push").length === 2);
  const pushes = x.host.calls.filter((c) => c.method === "vcs.push").map((c) => c.params as { checkout: string; noUpstream?: boolean });
  assert.deepEqual(pushes.map((p) => [p.checkout, p.noUpstream]).sort(), [["/o/api", undefined], ["/o/web", undefined]], "the new branch is pushed with its upstream set");
  await until(() => line("api") === "main, up to date, 1 change");
});

test("the phone's Review says why a repository's group could not be read", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  x.host.failing.add("vcs.status");
  const view = await mount(h(App.Provider, { value: x.app }, h(Review, { onOpen: () => {} })));
  t.after(() => view.unmount());
  await until(() => repos.every((r) => x.app.state.repoStatus[r.path]?.error !== undefined && !x.app.state.repoStatus[r.path]?.reading));
  await settled();
  const api = view.root.querySelector("section.repo-group[aria-label=api]")!;
  assert.match(api.textContent ?? "", /Could not be read/);
  assert.match(api.textContent ?? "", /The machine is busy/);
});

test("a diff open in the phone's grouped Review is read again when its file changes", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  x.host.diffs.set("app.ts", "@@ -1 +1 @@\n-old\n+first edit\n");
  const view = await mount(h(App.Provider, { value: x.app }, h(Review, { onOpen: () => {} })));
  t.after(() => view.unmount());
  await until(() => /app\.ts/.test(view.root.textContent ?? ""));
  const row = [...view.root.querySelectorAll<HTMLButtonElement>("section.repo-group[aria-label=web] button[aria-expanded]")].find((b) => /app\.ts/.test(b.textContent ?? ""))!;
  await settled(() => row.click());
  await until(() => /first edit/.test(view.root.textContent ?? ""));
  x.host.diffs.set("app.ts", "@@ -1 +1 @@\n-old\n+second edit\n");
  x.host.emit("files.changed", { projectId: x.p.id, checkout: "", paths: ["web/app.ts"] });
  await until(() => /second edit/.test(view.root.textContent ?? ""));
});

test("a file event from a worktree is not taken for the project folder's files", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  await until(() => Object.values(x.app.state.repoStatus).filter((r) => r.status).length === 3);
  await settled();
  let from = x.host.calls.length;
  // A worktree's own web/app.ts is no file of the repository web.
  x.host.emit("files.changed", { projectId: x.p.id, checkout: "/o/api-topic", paths: ["web/app.ts"] });
  await settled();
  assert.deepEqual(statusOrder(x, from), []);
  // An event from a repository's own folder names its files from there.
  from = x.host.calls.length;
  x.host.emit("files.changed", { projectId: x.p.id, checkout: "/o/web", paths: ["app.ts"] });
  await until(() => statusOrder(x, from).length > 0);
  assert.deepEqual(statusOrder(x, from), ["/o/web"]);
});

test("a file's tab is marked as in conflict from the status of the repository that holds it", { timeout: 20000 }, async (t) => {
  const x = await folderOfRepos();
  t.after(x.done);
  // web's app.ts is in conflict; api has a web/app.ts of its own that is not.
  x.host.repoChanges.set("/o/web", [{ ...change("app.ts"), conflict: true }]);
  x.host.repoChanges.set("/o/api", [change("main.go"), change("web/app.ts")]);
  const view = await mount(h(App.Provider, { value: x.app }, [h(ChangesTool, {}), h(EditorArea, {})]));
  t.after(() => view.unmount());
  await until(() => Object.values(x.app.state.repoStatus).filter((r) => r.status).length === 3);
  const marked = () => [...view.root.querySelectorAll(".tab-wrap.is-conflict")].map((w) => w.textContent ?? "");
  x.app.open({ kind: "file", path: "api/web/app.ts", checkout: "" });
  await settled();
  assert.deepEqual(marked(), [], "api's web/app.ts is not in conflict");
  x.app.open({ kind: "file", path: "web/app.ts", checkout: "" });
  await until(() => marked().length === 1);
  // With one repository picked, the mark is the same.
  x.app.setChangesRepo("web");
  await until(() => typeof x.app.state.status === "object" && x.app.state.status.checkout.path === "/o/web");
  await settled();
  assert.equal(marked().length, 1);
});

test("a repository ticked for a worktree set and then chosen as the session's own is unticked for good", async (t) => {
  let set: SetChoice | undefined;
  let choose: (repo: string) => void = () => {};
  const repos = [
    { path: "api", branch: "main" },
    { path: "web", branch: "main" },
    { path: "docs", branch: "main" },
  ];
  const Probe = () => {
    const [repo, setRepo] = useState("api");
    choose = setRepo;
    const choice: RepoChoice = { repos, repo, pick: setRepo };
    set = useSetChoice(choice);
    return null;
  };
  const view = await mount(h(Probe, {}));
  t.after(() => view.unmount());
  await settled(() => set!.tick("web", true));
  assert.deepEqual(set!.also, ["web"]);
  await settled(() => choose("web"));
  await settled(() => choose("api"));
  assert.deepEqual(set!.also, [], "web stays unticked once it was the chosen one");
});

test("in the phone's grouped Review, the diff buttons go on to the repository's next file and say where they landed", { timeout: 20000 }, async (t) => {
  const { Announcer } = await import("../src/app/announce.tsx");
  const x = await folderOfRepos();
  t.after(x.done);
  x.host.diffs.set("app.ts", "@@ -1 +1 @@\n-a\n+b\n");
  x.host.diffs.set("index.html", "@@ -1 +1 @@\n-c\n+d\n");
  const view = await mount(h(App.Provider, { value: x.app }, h(Review, { onOpen: () => {} })));
  const announcer = await mount(h(Announcer, {}));
  t.after(() => (view.unmount(), announcer.unmount()));
  const said = (text: string) => until(() => announcer.root.textContent === text);
  await until(() => /app\.ts/.test(view.root.textContent ?? ""));
  const row = [...view.root.querySelectorAll<HTMLButtonElement>("section.repo-group[aria-label=web] button[aria-expanded]")].find((b) => /app\.ts/.test(b.textContent ?? ""))!;
  await settled(() => row.click());
  await until(() => !!view.root.querySelector(".phone-diff [data-hunk]"));
  await settled(() => button(view.root, "Next change").click());
  assert.ok(document.activeElement === view.root.querySelector(".phone-diff [data-hunk]"));
  await said("Change 1 of 1, in app.ts.");
  await settled(() => button(view.root, "Next file").click());
  await said("File 2 of 2: index.html.");
  await until(() => /\+ d/.test(view.root.querySelector(".phone-diff")?.textContent ?? ""));
});
