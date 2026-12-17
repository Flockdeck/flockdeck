// A list that a filter or search left empty offers the one way back to
// everything, as a button beside what it says.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { GitLogTab } from "../src/gitlog/GitLog.tsx";
import { ProblemsView } from "../src/editor/lsp/Problems.tsx";
import { SessionsTool } from "../src/sessions/Sessions.tsx";
import { BranchesDialog } from "../src/gitlog/Branches.tsx";
import { RunsTab } from "../src/runs/RunsTab.tsx";
import { button, clipboard, mount, settled, until, window } from "./dom.ts";

async function desk(t: { after(f: () => unknown): void }, files: Record<string, string> = {}) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", files);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
  return { host, p, app };
}

const type = (root: ParentNode, label: string, value: string) =>
  settled(() => {
    const l = [...root.querySelectorAll("label")].find((x) => x.textContent === label)!;
    const input = root.querySelector<HTMLInputElement>(`[id="${l.getAttribute("for")}"]`)!;
    input.value = value;
    input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });

test("a git log filtered to nothing offers Clear filters, which lists the commits again", { timeout: 20000 }, async (t) => {
  const { host, app } = await desk(t);
  host.commits = [{ id: "3f9c1a2", parents: ["1"], author: "Claude", email: "", date: "2026-03-01T10:00:00Z", subject: "Return the failing field" }];
  const view = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Return the failing field"));
  await type(view.root, "Filter by path", "nowhere");
  await until(() => view.root.textContent!.includes("No commit matches."));
  await settled(() => button(view.root, "Clear filters").click());
  await until(() => view.root.textContent!.includes("Return the failing field"));
});

test("Problems with every kind hidden offers Show every kind, and with none says what it lists", { timeout: 20000 }, async (t) => {
  const { host, p, app } = await desk(t, { "a.ts": "a\n" });
  const view = await mount(h(App.Provider, { value: app }, h(ProblemsView, {})));
  t.after(() => view.unmount());
  assert.ok(view.root.textContent!.includes("No problems. The language servers report errors and warnings here."));
  app.desk.lsp.store.set({ problemsShown: [] });
  await settled(() =>
    host.emit("lsp.diagnostics", { projectId: p.id, checkout: "", language: "typescript", path: "a.ts", diagnostics: [{ range: { start: { line: 0, character: 0 }, end: { line: 0, character: 1 } }, severity: 1, message: "wrong" }] }),
  );
  await until(() => view.root.textContent!.includes("No problems of the kinds shown"));
  await settled(() => button(view.root, "Show every kind").click());
  await until(() => view.root.textContent!.includes("wrong"));
});

test("a conversation search that finds nothing offers Clear search, which lists the earlier conversations", { timeout: 20000 }, async (t) => {
  const { host, app } = await desk(t);
  host.earlier = [{ conversationId: "c1", title: "Fix the login form", updatedAt: "2026-03-01T10:00:00Z" }];
  host.transcripts.set("c1", "the login form");
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await settled(() => button(view.root.querySelector(".seg")!, "Earlier").click());
  await until(() => view.root.textContent!.includes("Fix the login form"));
  await type(view.root, "Search conversations", "zebra");
  await until(() => view.root.textContent!.includes("No conversation says that."));
  await settled(() => button(view.root, "Clear search").click());
  await until(() => view.root.textContent!.includes("Fix the login form"));
});

test("Read on a conversation a search found opens it with the words searched for, to open on the message that says them", { timeout: 20000 }, async (t) => {
  const { host, app } = await desk(t);
  host.earlier = [{ conversationId: "c1", title: "Fix the login form", updatedAt: "2026-03-01T10:00:00Z" }];
  host.transcripts.set("c1", "the login form");
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await settled(() => button(view.root.querySelector(".seg")!, "Earlier").click());
  await until(() => view.root.textContent!.includes("Fix the login form"));
  await type(view.root, "Search conversations", " login ");
  await until(() => !!view.root.querySelector(".earlier-snippet"));
  await settled(() => button(view.root, "Read").click());
  const tab = app.state.layout.groups.flatMap((g) => g.tabs).find((x) => x.kind === "conversation");
  assert.ok(tab?.kind === "conversation" && tab.find === "login", "the tab carries the words");
});

test("the phone's conversation search that finds nothing offers Clear search too", { timeout: 20000 }, async (t) => {
  const { Start } = await import("../src/phone/start/Start.tsx");
  const { host, app } = await desk(t);
  host.earlier = [{ conversationId: "c1", title: "Fix the login form", updatedAt: "2026-03-01T10:00:00Z" }];
  host.transcripts.set("c1", "the login form");
  const view = await mount(h(App.Provider, { value: app }, h(Start, { onStarted: () => {} })));
  t.after(() => view.unmount());
  await settled(() => button(view.root.querySelector(".seg")!, "Earlier").click());
  await until(() => view.root.textContent!.includes("Fix the login form"));
  await type(view.root, "Search conversations", "zebra");
  await until(() => view.root.textContent!.includes("No conversation says that."));
  await settled(() => button(view.root, "Clear search").click());
  await until(() => view.root.textContent!.includes("Fix the login form"));
});

test("an audit log filtered to nothing offers Clear filters", { timeout: 20000 }, async (t) => {
  const { AuditLog } = await import("../src/settings/AuditLog.tsx");
  const { host, app } = await desk(t);
  host.audit = [{ time: "2026-03-01T10:00:00Z", deviceId: "d1", action: "session.start", target: "Fix the form", outcome: "ok" }];
  const view = await mount(h(App.Provider, { value: app }, h(AuditLog, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Fix the form"));
  await settled(() => {
    const input = view.root.querySelector<HTMLInputElement>("input[aria-label=Filter]")!;
    input.value = "zebra";
    input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await until(() => view.root.textContent!.includes("No events match."));
  await settled(() => button(view.root, "Clear filters").click());
  await until(() => view.root.textContent!.includes("Fix the form"));
});

test("Stashes with none says what a stash is and opens Changes, where one is made", { timeout: 20000 }, async (t) => {
  const { StashesTab, noStashesText } = await import("../src/gitlog/Stashes.tsx");
  const { app } = await desk(t);
  const shown: string[] = [];
  app.showTool = (tool) => void shown.push(tool);
  const view = await mount(h(App.Provider, { value: app }, h(StashesTab, { checkout: "" })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes(noStashesText));
  assert.equal(noStashesText, "No stashes. A stash sets changes aside without committing them. Stash files from Changes.");
  await settled(() => button(view.root, "Open Changes").click());
  assert.deepEqual(shown, ["changes"]);
});

test("a project's history with no versions kept says when one is kept", { timeout: 20000 }, async (t) => {
  const { FolderHistory } = await import("../src/history/HistoryTab.tsx");
  const { app } = await desk(t);
  const view = await mount(h(App.Provider, { value: app }, h(FolderHistory, { tab: { kind: "folderHistory", path: "", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("kept yet"));
  assert.equal(view.root.textContent, "No versions of files in the project are kept yet. One is kept each time a file is opened, saved or changed.");
});

test("the phone's Review in a folder without git says what still works", { timeout: 20000 }, async (t) => {
  const { Review } = await import("../src/phone/review/Review.tsx");
  const host = new FakeHost();
  host.notGit = true;
  host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
  const view = await mount(h(App.Provider, { value: app }, h(Review, { onOpen: () => {} })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("not a git repository"));
  assert.ok(view.root.textContent!.includes("This folder is not a git repository. Review needs git; sessions and files still work."));
});

test("Review with no checks says what a check is, and Create checks.json makes the file to fill in and opens it", { timeout: 20000 }, async (t) => {
  const { ReviewTool, noChecksText, checksStarter } = await import("../src/review/Review.tsx");
  const { app, host, p } = await desk(t);
  await app.refreshStatus();
  const view = await mount(h(App.Provider, { value: app }, h(ReviewTool, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes(noChecksText));
  assert.equal(noChecksText, "No checks yet. Checks are commands, such as tests or a linter, that run before a merge. Each is a name and a command in .flockdeck/checks.json.");
  // The starter is what the machine reads: one check, its command to fill in.
  assert.deepEqual(JSON.parse(checksStarter), { checks: [{ name: "tests", command: "" }] });
  await settled(() => button(view.root, "Create checks.json").click());
  await until(() => app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "file" && x.path === ".flockdeck/checks.json")));
  assert.equal(host.files.get(p.id)!.get(".flockdeck/checks.json")?.text, checksStarter);
  // Pressed again, the file is there: it opens, and nothing is said to have failed.
  await settled(() => button(view.root, "Create checks.json").click());
  await settled();
  assert.ok(view.root.querySelector(".field-error, [role=alert]") === null);
});

test("Create checks.json under a branch's review makes the file in the project folder, and says when the branch has it", { timeout: 20000 }, async (t) => {
  const { ReviewTool, checksOnBranchText } = await import("../src/review/Review.tsx");
  const { app, host } = await desk(t);
  await app.refreshStatus();
  app.store.set({ reviewCheckout: "/work/orchard-wt/readme" });
  const view = await mount(h(App.Provider, { value: app }, h(ReviewTool, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.textContent!.includes("No checks yet"));
  await settled(() => button(view.root, "Create checks.json").click());
  await until(() => app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "file" && x.path === ".flockdeck/checks.json" && x.checkout === "")));
  assert.deepEqual(host.calls.filter((c) => c.method === "files.create").map((c) => [c.params.path, c.params.checkout]), [[".flockdeck", ""], [".flockdeck/checks.json", ""]]);
  assert.equal((app.state.toast as { text: string }).text, checksOnBranchText);
});

test("a problem's menu copies the whole of it with its place, and its row shows a long message whole on hover", { timeout: 20000 }, async (t) => {
  const { host, p, app } = await desk(t, { "a.ts": "a\n" });
  const written = clipboard(t, async () => "");
  const view = await mount(h(App.Provider, { value: app }, h(ProblemsView, {})));
  t.after(() => view.unmount());
  const message = "Type 'string' is not assignable to type 'number'.\n  The expected type comes from property 'n'.";
  await settled(() =>
    host.emit("lsp.diagnostics", { projectId: p.id, checkout: "", language: "typescript", path: "a.ts", diagnostics: [{ range: { start: { line: 2, character: 4 }, end: { line: 2, character: 5 } }, severity: 1, source: "ts", message }] }),
  );
  await until(() => !!view.root.querySelector(".lsp-row.problems-item"));
  assert.equal(view.root.querySelector<HTMLElement>(".lsp-row.problems-item")!.title, message);
  await settled(() => view.root.querySelector(".lsp-row.problems-item")!.closest("li")!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 5, clientY: 5 })));
  await settled(() => [...view.root.querySelectorAll<HTMLElement>("[role=menuitem]")].find((m) => m.textContent?.startsWith("Copy problem"))!.click());
  await until(() => written.length === 1);
  assert.equal(written[0], `a.ts:3:5: ts: ${message}`);
});

test("a project folder without git can be made a repository from Changes and from the phone's Review, and its files become changes", { timeout: 30000 }, async (t) => {
  const { ChangesTool: Changes } = await import("../src/changes/Changes.tsx");
  const { Review } = await import("../src/phone/review/Review.tsx");
  for (const [width, view] of [[1440, Changes], [390, Review]] as const) {
    const host = new FakeHost();
    host.notGit = true;
    const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
    host.changes.set(p.id, [{ path: "a.txt", index: "?", worktree: "?", conflict: false }]);
    const app = deskController(createClient(host.connect), memoryStorage(), width);
    t.after(() => app.dispose());
    await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
    const v = await mount(h(App.Provider, { value: app }, h(view as (p: { onOpen: () => void }) => preact.JSX.Element, { onOpen: () => {} })));
    t.after(() => v.unmount());
    await until(() => v.root.textContent!.includes("Create a git repository"));
    assert.match(v.root.textContent!, /Nothing is committed: its files become changes for your first commit/);
    await settled(() => button(v.root, "Create a git repository").click());
    await until(() => app.state.status !== "nogit" && typeof app.state.status === "object");
    assert.ok(host.calls.some((c) => c.method === "vcs.init"), String(width));
    await until(() => !v.root.textContent!.includes("not a git repository"));
  }
});

test("an older host has Create a git repository disabled, with why", { timeout: 20000 }, async (t) => {
  const { ChangesTool: Changes } = await import("../src/changes/Changes.tsx");
  const host = new FakeHost();
  host.notGit = true;
  host.minor = 11;
  host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
  const v = await mount(h(App.Provider, { value: app }, h(Changes, {})));
  t.after(() => v.unmount());
  await until(() => v.root.textContent!.includes("Create a git repository"));
  assert.ok(button(v.root, "Create a git repository").getAttribute("aria-disabled") === "true" || button(v.root, "Create a git repository").disabled);
  assert.match(v.root.textContent!, /Update Flockdeck on .* to make this folder a git repository\./);
});

test("Worktrees in a folder without git says what it needs, with the way on, not git's refusal", { timeout: 20000 }, async (t) => {
  const { Trees } = await import("../src/trees/Trees.tsx");
  const host = new FakeHost();
  host.notGit = true;
  host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
  await app.refreshStatus();
  const v = await mount(h(App.Provider, { value: app }, h(Trees, {})));
  t.after(() => v.unmount());
  await until(() => v.root.textContent!.includes("This folder is not a git repository"));
  assert.ok(button(v.root, "Create a git repository"));
  assert.doesNotMatch(v.root.textContent!, /fatal/);
});

test("a repository a stopped git left locked says so in Changes and on the phone's Review, and Unlock clears it", { timeout: 30000 }, async (t) => {
  const { ChangesTool } = await import("../src/changes/Changes.tsx");
  const { Review } = await import("../src/phone/review/Review.tsx");
  const { staleLockText } = await import("../src/changes/StaleLock.tsx");
  for (const [width, view] of [[1440, ChangesTool], [390, Review]] as const) {
    const host = new FakeHost();
    host.staleLock = true;
    host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
    const app = deskController(createClient(host.connect), memoryStorage(), width);
    t.after(() => app.dispose());
    await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
    const v = await mount(h(App.Provider, { value: app }, h(view as (p: { onOpen: () => void }) => preact.JSX.Element, { onOpen: () => {} })));
    t.after(() => v.unmount());
    await until(() => v.root.textContent!.includes(staleLockText));
    await settled(() => button(v.root, "Unlock").click());
    await until(() => !v.root.textContent!.includes(staleLockText));
    assert.ok(host.calls.some((c) => c.method === "vcs.unlock"), String(width));
  }
});

test("a folder without git is known by the host's reason, whatever its words, and by its words from a host before minor 18", { timeout: 20000 }, async (t) => {
  const { HostError } = await import("../src/net/transport.ts");
  for (const [reason, message, nogit] of [
    ["not_repo", "this folder has no repository", true],
    [undefined, "this folder is not a git repository", true],
    [undefined, "this folder has no repository", false],
  ] as const) {
    const host = new FakeHost();
    host.addProject("orchard", "/work/orchard");
    const app = deskController(createClient(host.connect), memoryStorage());
    t.after(() => app.dispose());
    await until(() => app.state.conn.status === "connected" && typeof app.state.status === "object");
    const call = app.transport.call.bind(app.transport);
    app.transport.call = ((m: string, p: unknown) => (m === "vcs.status" ? Promise.reject(new HostError("not_found", message, undefined, reason)) : call(m as never, p as never))) as typeof app.transport.call;
    await app.refreshStatus();
    assert.equal(app.state.status === "nogit", nogit, `${reason ?? "no reason"}: ${message}`);
  }
});

test("sessions filtered to nothing offer Show all sessions, which lists them again", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  for (const name of ["Fix login", "Docs", "Tests", "Lint", "Release", "Search"]) host.addSession(p.id, name);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) >= 6);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => [...view.root.querySelectorAll("label")].some((l) => l.textContent === "Filter sessions"));
  await type(view.root, "Filter sessions", "nothing like it");
  await until(() => view.root.querySelector(".tool-body")!.textContent!.includes("No sessions match."));
  await settled(() => button(view.root, "Show all sessions").click());
  await until(() => view.root.textContent!.includes("Fix login"));
});

test("with only main and no remote, Branches says so plainly; filtered to nothing it offers Clear filter", { timeout: 20000 }, async (t) => {
  const { host, app } = await desk(t);
  host.branches = ["main"];
  host.remoteBranches = [];
  host.tags = [];
  const view = await mount(h(App.Provider, { value: app }, h(BranchesDialog, { close: () => {} })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("No remote branches."));
  assert.ok(view.root.textContent!.includes("No tags."));
  assert.ok(!view.root.textContent!.includes("matches"), "nothing was filtered");
  await type(view.root, "Filter", "zebra");
  await until(() => view.root.textContent!.includes("No branch or tag matches."));
  await settled(() => button(view.root, "Clear filter").click());
  await until(() => view.root.textContent!.includes("main"));
  assert.ok(!view.root.textContent!.includes("No branch or tag matches."));
});

test("with no run configurations, Runs says what one is and how to add one", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  const view = await mount(h(App.Provider, { value: app }, h(RunsTab, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("No run configurations yet."));
  assert.match(view.root.textContent!, /A run configuration is a command to run in the project/);
  assert.ok(button(view.root, "New run configuration"));
});

test("a check's output links the files it names, opening each at its line in the checkout reviewed", { timeout: 20000 }, async (t) => {
  const { ReviewTool } = await import("../src/review/Review.tsx");
  const { app, host, p } = await desk(t);
  await app.refreshStatus();
  host.checks = {
    ...host.checks,
    present: true,
    allowed: true,
    checks: [{ name: "lint", command: "eslint ." }],
    runs: [{ projectId: p.id, commit: host.checks.commit, name: "lint", command: "eslint .", exit: 1, startedAt: "", logFile: "lint" }],
  };
  host.checkOutput = "src/app.ts:12:5 error no-unused-vars\n./lib/b.py(3) warning\n/tmp/x/c.go:9: not a project path\nsee https://example.com/a.ts:4\n";
  app.store.set({ reviewCheckout: "/work/orchard-wt/fix" });
  const view = await mount(h(App.Provider, { value: app }, h(ReviewTool, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".check-row"));
  await settled(() => button(view.root.querySelector(".check-row")!, "Output").click());
  await until(() => !!view.root.querySelector("pre.output a"));
  const pre = view.root.querySelector("pre.output")!;
  assert.equal(pre.textContent, host.checkOutput, "the text is all there, as printed");
  assert.deepEqual([...pre.querySelectorAll("a")].map((a) => a.textContent), ["src/app.ts:12:5", "./lib/b.py(3)"]);
  const opened: unknown[] = [];
  const open = app.open.bind(app);
  app.open = ((x: Parameters<typeof app.open>[0]) => (opened.push(x), open(x))) as typeof app.open;
  for (const a of pre.querySelectorAll("a")) await settled(() => (a as HTMLElement).click());
  assert.deepEqual(opened, [
    { kind: "file", path: "src/app.ts", checkout: "/work/orchard-wt/fix", line: 12 },
    { kind: "file", path: "lib/b.py", checkout: "/work/orchard-wt/fix", line: 3 },
  ]);
});
