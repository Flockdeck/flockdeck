// Git tools of Changes and the log: undo the last commit, the log's filters
// and a folder's log, ignore, partial stash and stash to a branch, comparing
// the working tree with a branch, patches, and bisect.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { ChangesTool } from "../src/changes/Changes.tsx";
import { GitLogTab } from "../src/gitlog/GitLog.tsx";
import { StashesTab } from "../src/gitlog/Stashes.tsx";
import { CompareTreeTab } from "../src/compare/CompareTreeTab.tsx";
import { applyClipboardPatch } from "../src/changes/patch.ts";
import { bisectText, startBisect } from "../src/gitlog/Bisect.tsx";
import { ignorePath, ignoreLine, withIgnored } from "../src/files/ignore.ts";
import { fileKey } from "../src/files/buffers.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { button, isOff, mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

async function setup(t: { after(f: () => unknown): void }, files: Record<string, string> = { "a.txt": "a\n" }) {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard", files);
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: project.id, checkout: "" });
  await app.refreshStatus();
  const view = await mount(h(App.Provider, { value: app }, [h(ChangesTool, {}), h(Dialogs, {})]));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await settled();
  return { host, app, view, projectId: project.id };
}

const sent = (host: FakeHost, method: string) => host.calls.filter((c) => c.method === method).map((c) => c.params);
const dialog = (root: HTMLElement) => root.querySelector<HTMLElement>('[role="dialog"]')!;

test("Undo last commit takes it off the branch, staged, and puts its message back", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t);
  host.headMessage = "Fix the parser\n\nIt dropped the last line.";
  host.headParents = ["b".repeat(40)];
  await settled(() => button(view.root, "Undo last commit...").click());
  assert.match(dialog(view.root).textContent!, /Undo "Fix the parser"\?/);
  await settled(() => button(dialog(view.root), "Undo commit").click());
  assert.deepEqual(sent(host, "vcs.reset").map((p) => [p.commit, p.mode, p.expectedHead]), [["b".repeat(40), "soft", host.head]]);
  assert.equal(app.state.commitMessage, "Fix the parser\n\nIt dropped the last line.");
});

test("Undo last commit is refused for the first commit and a merge", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t);
  for (const parents of [[], ["b".repeat(40), "c".repeat(40)]]) {
    host.headParents = parents;
    await settled(() => button(view.root, "Undo last commit...").click());
    assert.equal(app.state.dialog, undefined);
    assert.match(view.root.textContent!, parents.length ? /is a merge/ : /is the first one/);
  }
  assert.deepEqual(sent(host, "vcs.reset"), []);
});

test("the git log is filtered by author, message and path, and a filtered log offers no reset", { timeout: 20000 }, async (t) => {
  const { host, app } = await setup(t);
  const id = (n: string) => n.repeat(40);
  host.commits = [
    { id: id("2"), parents: [id("1")], author: "Grace", email: "", date: "2026-03-01T10:00:00Z", subject: "Two" },
    { id: id("1"), parents: [], author: "Ada", email: "", date: "2026-03-01T09:00:00Z", subject: "One" },
  ];
  const log = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => log.unmount());
  await until(() => log.root.querySelectorAll(".change").length === 2);
  const type = (label: string, value: string) =>
    settled(() => {
      const l = [...log.root.querySelectorAll("label")].find((x) => x.textContent === label)!;
      const el = log.root.querySelector<HTMLInputElement>(`[id="${l.htmlFor}"]`)!;
      el.value = value;
      el.dispatchEvent(new Event("input", { bubbles: true }));
    });
  // What a filter finds is said by a region that was there before, so it is read out.
  const regions = [...log.root.querySelectorAll("[role=status]")];
  await type("Filter by author", "grace");
  await type("Filter by message", "two");
  await type("Filter by path", "lib");
  const last = sent(host, "vcs.log").at(-1)!;
  assert.deepEqual([last.author, last.text, last.path], ["grace", "two", "lib"]);
  await until(() => regions.some((s) => /^\d+ matching commits?\.$/.test(s.textContent!)));
  await settled(() => log.root.querySelectorAll(".change")[1]!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  const items = [...log.root.querySelectorAll('[role="menuitem"]')].map((b) => b.textContent);
  assert.ok(!items.includes("Reset branch to here..."), "the first commit of a filtered log need not be HEAD");
});

test("an ignore line matches only its path: anchored, glob characters and trailing spaces escaped", () => {
  assert.equal(ignoreLine("build/out.log", false), "/build/out.log");
  assert.equal(ignoreLine("dist", true), "/dist/");
  assert.equal(ignoreLine("tmp/", false), "/tmp/", "an untracked folder as status names it");
  assert.equal(ignoreLine("a*b?[c].txt", false), "/a\\*b\\?\\[c\\].txt");
  assert.equal(ignoreLine("!important", false), "/!important", "the slash keeps a ! from negating");
  assert.equal(ignoreLine("#notes", false), "/#notes", "or a # from commenting");
  assert.equal(ignoreLine("back\\slash", false), "/back\\\\slash");
  assert.equal(ignoreLine("odd ", false), "/odd\\ ");
  assert.throws(() => ignoreLine("a\n!secret", false), /line break/);
});

test("a line goes at the end in the file's own line ending, once", () => {
  assert.equal(withIgnored("", "/a"), "/a\n");
  assert.equal(withIgnored("x\r\ny", "/a"), "x\r\ny\r\n/a\r\n", "a missing last newline is added first");
  assert.equal(withIgnored("x\n", "/a"), "x\n/a\n");
  assert.equal(withIgnored("x\r\n/a\r\n", "/a"), undefined);
});

test("ignoring writes .gitignore as a save does, makes it if missing, and never writes over unsaved edits", { timeout: 20000 }, async (t) => {
  const { host, app, projectId } = await setup(t, { "a.txt": "a\n", "b.txt": "b\n" });
  const at = { projectId, checkout: "" };
  const file = () => host.files.get(projectId)!.get(".gitignore")?.text;
  assert.equal(await ignorePath(app, at, "a.txt", false), true);
  assert.equal(file(), "/a.txt\n");
  assert.equal(await ignorePath(app, at, "b.txt", false), true);
  assert.equal(file(), "/a.txt\n/b.txt\n");
  assert.equal(await ignorePath(app, at, "b.txt", false), false, "already there");
  assert.equal(app.buffers.get(fileKey({ ...at, path: ".gitignore" })), undefined, "a buffer read only for this is let go");
  const ref = { ...at, path: ".gitignore" };
  await app.buffers.open(ref);
  app.buffers.edit(fileKey(ref), "mine\n");
  await assert.rejects(ignorePath(app, at, "c.txt", false), /unsaved changes/);
  assert.equal(file(), "/a.txt\n/b.txt\n");
});

test("only the checked files are stashed, and never an untracked one", { timeout: 20000 }, async (t) => {
  const { host, app, view, projectId } = await setup(t);
  host.changes.set(projectId, [
    { path: "a.txt", index: ".", worktree: "M", conflict: false },
    { path: "b.txt", index: ".", worktree: "M", conflict: false },
    { path: "new.txt", index: "?", worktree: "?", conflict: false },
  ]);
  await app.refreshStatus();
  await settled();
  const row = (path: string) => [...view.root.querySelectorAll<HTMLElement>(".change")].find((r) => r.textContent?.includes(path))!;
  const menu = async (path: string) => {
    await settled(() => row(path).dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
    return [...view.root.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')];
  };
  assert.ok(!(await menu("new.txt")).some((b) => b.textContent?.startsWith("Stash")), "untracked files are not stashed");
  await settled(() => (document.activeElement as HTMLElement | null)?.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
  assert.ok((await menu("a.txt")).some((b) => b.textContent === "Stash 2 checked files..."), "the untracked one is not counted");
  await settled(() => (document.activeElement as HTMLElement | null)?.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
  await settled(() => row("b.txt").querySelector<HTMLInputElement>("input[type=checkbox]")!.click());
  const item = (await menu("a.txt")).find((b) => b.textContent === "Stash this file...")!;
  await settled(() => item.click());
  assert.match(dialog(view.root).textContent!, /Stash the changes to a\.txt/);
  const message = dialog(view.root).querySelector<HTMLInputElement>("input")!;
  await settled(() => {
    message.value = "just a";
    message.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await settled(() => button(dialog(view.root), "Stash").click());
  assert.deepEqual(sent(host, "vcs.stash").map((p) => p.paths), [["a.txt"]]);
  const st = app.state.status;
  assert.deepEqual(st && st !== "nogit" ? st.changes.map((c) => c.path) : st, ["b.txt", "new.txt"]);
});

test("a stash is applied to a new branch made where it was made", { timeout: 20000 }, async (t) => {
  const { host, app, projectId } = await setup(t);
  host.stashList = [{ id: "s1", message: "On main: wip", date: "2026-03-01T10:00:00Z" }];
  const tab = await mount(h(App.Provider, { value: app }, [h(StashesTab, { checkout: "" }), h(Dialogs, {})]));
  t.after(() => tab.unmount());
  await until(() => !!tab.root.querySelector(".change"));
  await settled(() => button(tab.root, "To branch...").click());
  const input = dialog(tab.root).querySelector<HTMLInputElement>("input")!;
  await settled(() => {
    input.value = "from-stash";
    input.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await settled(() => button(dialog(tab.root), "Create").click());
  assert.deepEqual(sent(host, "vcs.stashBranch"), [{ projectId, checkout: "", id: "s1", name: "from-stash" }]);
});

test("the working tree against a branch lists the files that differ, each opening a comparison", { timeout: 20000 }, async (t) => {
  const { host, app, projectId } = await setup(t);
  host.worktreeFiles = [
    { path: "a.txt", status: "M" },
    { path: "new.txt", from: "old.txt", status: "R" },
  ];
  const tab = await mount(h(App.Provider, { value: app }, h(CompareTreeTab, { tab: { kind: "compareTree", checkout: "", ref: "main" } })));
  t.after(() => tab.unmount());
  await until(() => tab.root.querySelectorAll(".change").length === 2);
  assert.deepEqual(sent(host, "vcs.worktreeDiff"), [{ projectId, checkout: "", ref: "main" }]);
  assert.match(tab.root.textContent!, /renamed from old\.txt/);
  await settled(() => button(tab.root, "a.txt").click());
  assert.deepEqual(app.activeTab(), { kind: "compareRef", path: "a.txt", checkout: "", ref: "main" });
  // A commit that moves the branch, in any of the project's checkouts, reads it again.
  host.emit("vcs.changed", { projectId, checkout: "/work/orchard-wt/other" });
  await until(() => sent(host, "vcs.worktreeDiff").length === 2);
});

test("a patch from the clipboard is checked, then applied only once the files it changes are confirmed", { timeout: 20000 }, async (t) => {
  const { host, app, view, projectId } = await setup(t);
  await settled(() => applyClipboardPatch(app, { projectId, checkout: "" }, async () => "the patch"));
  assert.deepEqual(sent(host, "vcs.applyPatch"), [{ projectId, checkout: "", patch: "the patch", check: true }]);
  assert.match(dialog(view.root).textContent!, /Apply the patch from the clipboard\?.*It changes a\.txt\./);
  await settled(() => button(dialog(view.root), "Apply").click());
  assert.deepEqual(sent(host, "vcs.applyPatch").at(-1), { projectId, checkout: "", patch: "the patch" });
});

test("a bisect is marked by hand until it names the first bad commit, offers no continue, and ends", { timeout: 20000 }, async (t) => {
  const { host, app, view, projectId } = await setup(t);
  await settled(() => startBisect(app, { projectId, checkout: "" }, "a".repeat(40)));
  assert.deepEqual(sent(host, "vcs.bisectStart"), [{ projectId, checkout: "", good: "a".repeat(40) }]);
  await until(() => /Testing dddddddd\. 4 commits left to look at\./.test(view.root.textContent!));
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => /Continue|^Commit/.test(b.textContent!)) || isOff(button(view.root, "Commit")), "nothing continues a bisect");
  assert.match(view.root.querySelector(".card [role=status]")!.textContent!, /4 commits left/);
  await settled(() => button(view.root, "Bad").click());
  const good = button(view.root, "Good");
  good.focus();
  await settled(() => good.click());
  assert.deepEqual(sent(host, "vcs.bisectMark").map((p) => p.mark), ["bad", "good"]);
  await until(() => /The first bad commit is dddddddd\./.test(view.root.textContent!));
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "Good"), "a found bisect is not marked further");
  // The focus was on Good, which has gone: it moves to the commit found.
  await until(() => document.activeElement?.textContent === "Show commit dddddddd");
  await settled(() => button(view.root, "End bisect").click());
  assert.equal(sent(host, "vcs.abort").length, 1);
});

test("a bisect with the repository's own terms is shown escaped, and not marked here", () => {
  const text = bisectText({ active: true, good: [], skipped: [], remaining: 0, terms: ["new\u001b[2J", "old"] });
  assert.doesNotMatch(text, /\u001b/);
  assert.match(text, /Mark them in a terminal/);
});

test("on a slow host, a second press of Good is not sent while the first mark is under way", { timeout: 20000 }, async (t) => {
  const { host, app, view, projectId } = await setup(t);
  await settled(() => startBisect(app, { projectId, checkout: "" }, "a".repeat(40)));
  await until(() => /Testing dddddddd/.test(view.root.textContent!));
  let release!: () => void;
  const held = new Promise<void>((r) => (release = r));
  const call = app.transport.call.bind(app.transport);
  app.transport.call = ((method: string, params: unknown) => (method === "vcs.bisectMark" ? held.then(() => call(method as never, params as never)) : call(method as never, params as never))) as typeof app.transport.call;
  await settled(() => button(view.root, "Good").click());
  await settled(() => button(view.root, "Good").click());
  await settled(() => button(view.root, "End bisect").click());
  release();
  await settled();
  await settled();
  assert.equal(sent(host, "vcs.bisectMark").length, 1, "the second press marked another commit");
  assert.equal(sent(host, "vcs.abort").length, 0, "End ran under the mark");
});
