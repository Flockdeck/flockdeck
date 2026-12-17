import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { EditorView } from "@codemirror/view";
import { alignedLine, hasMarkers, hunks, keep, panes, sideName, sidesOf } from "../src/conflict/model.ts";
import { Controller } from "../src/app/controller.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { ConflictTab } from "../src/conflict/ConflictTab.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { button, mount, settled, until, isOff } from "./dom.ts";

const text = "a\r\n<<<<<<< HEAD\r\nmine\r\n||||||| base\r\nold\r\n=======\r\nyours\r\n>>>>>>> other\r\nb\r\n<<<<<<< HEAD\r\n=======\r\ny2\r\n>>>>>>> other\r\n";

test("conflict blocks are read and replaced one at a time", () => {
  const found = hunks(text);
  assert.equal(found.length, 2);
  assert.deepEqual([found[0]!.ours, found[0]!.theirs, found[0]!.oursName, found[0]!.theirsName, found[0]!.line], ["mine\r\n", "yours\r\n", "HEAD", "other", 2]);
  const once = keep(text, found[0]!, "both");
  assert.ok(once.startsWith("a\r\nmine\r\nyours\r\nb\r\n"));
  assert.ok(hasMarkers(once));
  const done = keep(once, hunks(once)[0]!, "theirs");
  assert.equal(done, "a\r\nmine\r\nyours\r\nb\r\ny2\r\n");
  assert.equal(hasMarkers(done), false);
  assert.equal(hasMarkers("Title\n=======\n"), false);
  assert.equal(hunks("<<<<<<< x\nunfinished\n").length, 0);
});

test("a heading underline inside a side is not taken as the separator", () => {
  const md = "<<<<<<< HEAD\nTitle\n=======\nmine\n=======\ntheirs\n>>>>>>> other\n";
  const h = hunks(md)[0]!;
  assert.equal(h.ambiguous, true);
  assert.equal(keep(md, h, "ours"), md);
  const diff3 = "<<<<<<< HEAD\nTitle\n=======\nmine\n||||||| base\nold\n=======\ntheirs\n>>>>>>> other\n";
  const d = hunks(diff3)[0]!;
  assert.deepEqual([d.ambiguous, d.ours, d.theirs], [false, "Title\n=======\nmine\n", "theirs\n"]);
});

test("a block's original, between ||||||| and =======, can be kept", () => {
  const b = hunks(text)[0]!;
  assert.equal(b.base, "old\r\n");
  assert.ok(keep(text, b, "base").startsWith("a\r\nold\r\nb\r\n"));
  const two = hunks(text)[1]!;
  assert.equal(two.base, undefined);
  assert.equal(keep(text, two, "base"), text, "with no original, nothing is kept");
});

async function conflictTab(t: { after(f: () => unknown): void }, file: string, underWay?: (host: FakeHost) => void) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": file });
  host.changes.set(p.id, [{ path: "a.txt", index: "U", worktree: "U", conflict: true }]);
  underWay?.(host);
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: p.id, checkout: "" });
  await app.refreshStatus();
  const view = await mount(h(App.Provider, { value: app }, [h(ConflictTab, { tab: { kind: "conflict", checkout: "", path: "a.txt" } }), h(Dialogs, {})]));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await until(() => view.root.querySelectorAll(".merge-pane .cm-content").length === 3);
  return { host, app, view };
}

test("a block shows yours, the original and theirs, and each can be kept", { timeout: 20000 }, async (t) => {
  const { app, view } = await conflictTab(t, "x\n<<<<<<< HEAD\nmine\n||||||| base\nold\n=======\nyours\n>>>>>>> other\n");
  const titles = [...view.root.querySelectorAll(".conflict-side .conflict-bar span")].map((s) => s.textContent);
  assert.deepEqual(titles, ["main", "Before both changes", "other"]);
  assert.deepEqual([...view.root.querySelectorAll(".conflict-lines")].map((p) => p.textContent), ["mine", "old", "yours"]);
  await settled(() => view.root.querySelector<HTMLButtonElement>('[aria-label="Keep the original for conflict 1"]')!.click());
  const key = Object.keys(app.buffers.store.get().all)[0]!;
  assert.equal(app.buffers.get(key)!.text, "x\nold\n");
});

test("taking one side whole asks first, then resolves with it", { timeout: 20000 }, async (t) => {
  const { host, view } = await conflictTab(t, "<<<<<<< HEAD\nmine\n=======\nyours\n>>>>>>> other\n");
  assert.equal(view.root.querySelectorAll(".conflict-side").length, 0, "no columns without an original: the panes show both sides");
  await settled(() => button(view.root, "Take other whole...").click());
  assert.equal(host.calls.some((c) => c.method === "vcs.resolve"), false);
  await settled(() => button(view.root.querySelector("[role=dialog]")!, "Take other").click());
  await until(() => host.calls.some((c) => c.method === "vcs.resolve"));
  assert.equal(host.calls.find((c) => c.method === "vcs.resolve")!.params.take, "theirs");
});

test("the merge editor's panes are the result with each block as yours and as theirs, lined up by block", () => {
  const result = "a\n<<<<<<< HEAD\nm1\nm2\n||||||| base\no\n=======\nt1\n>>>>>>> other\nb\n<<<<<<< HEAD\n=======\ny\n>>>>>>> other\nc\n";
  const p = panes(result);
  assert.equal(p.left, "a\nm1\nm2\nb\nc\n");
  assert.equal(p.right, "a\nt1\nb\ny\nc\n");
  assert.deepEqual(
    p.segments.map((s) => [s.block, s.left, s.mid, s.right]),
    [
      [undefined, { start: 1, count: 1 }, { start: 1, count: 1 }, { start: 1, count: 1 }],
      [0, { start: 2, count: 2 }, { start: 2, count: 8 }, { start: 2, count: 1 }],
      [undefined, { start: 4, count: 1 }, { start: 10, count: 1 }, { start: 3, count: 1 }],
      [1, { start: 5, count: 0 }, { start: 11, count: 4 }, { start: 4, count: 1 }],
      [undefined, { start: 5, count: 1 }, { start: 15, count: 1 }, { start: 5, count: 1 }],
    ],
  );
  // b sits beside b; a line inside a longer block sits beside the other's last.
  assert.equal(alignedLine(p, "mid", 10, "left"), 4);
  assert.equal(alignedLine(p, "mid", 10, "right"), 3);
  assert.equal(alignedLine(p, "mid", 7, "right"), 2);
  assert.equal(alignedLine(p, "left", 3, "mid"), 3);
  // A side with no lines in a block sits at where the block would be.
  assert.equal(alignedLine(p, "mid", 12, "left"), 5);
  assert.equal(alignedLine(p, "right", 5, "mid"), 15);
  const plain = panes("no conflict\n");
  assert.deepEqual([plain.left, plain.right, plain.segments.length], ["no conflict\n", "no conflict\n", 1]);
});

const two = "a\n<<<<<<< HEAD\nmine\n=======\ntheirs\n>>>>>>> other\nb\n<<<<<<< HEAD\nm2\n=======\nt2\n>>>>>>> other\nc\n";
const panesText = (root: HTMLElement) => [...root.querySelectorAll(".merge-pane .cm-content")].map((c) => [...c.querySelectorAll(".cm-line")].map((l) => l.textContent).join("|"));
const bufferText = (app: Controller) => app.buffers.get(Object.keys(app.buffers.store.get().all)[0]!)!.text;

test("the merge editor shows yours, the result and theirs, and the gutter takes a side into the result", { timeout: 20000 }, async (t) => {
  const { app, view } = await conflictTab(t, two);
  assert.deepEqual(
    [...view.root.querySelectorAll(".merge-title")].map((x) => x.textContent),
    ["main", "Result, editable", "other"],
  );
  const [left, , right] = panesText(view.root);
  assert.equal(left, "a|mine|b|m2|c|");
  assert.equal(right, "a|theirs|b|t2|c|");
  const take = (label: string) => view.root.querySelector<HTMLButtonElement>(`.merge-take[aria-label="${label}"]`)!;
  assert.ok(take("Take main for conflict 2") && take("Keep both for conflict 1"));
  assert.equal(take("Take main for conflict 2").tabIndex, -1, "a gutter button, hidden from screen readers, is a Tab stop");
  await settled(() => take("Take other for conflict 1").click());
  assert.equal(bufferText(app), "a\ntheirs\nb\n<<<<<<< HEAD\nm2\n=======\nt2\n>>>>>>> other\nc\n");
  await until(() => panesText(view.root)[0] === "a|theirs|b|m2|c|");
  assert.match(view.root.textContent!, /Conflict 1 of 1\./);
  assert.equal(view.root.querySelector(".merge-editor [role=status]")!.textContent, "Took other for conflict 1. 1 conflict left.");
  assert.ok(isOff(button(view.root, "Apply")));
  await settled(() => take("Keep both for conflict 1").click());
  assert.equal(bufferText(app), "a\ntheirs\nb\nm2\nt2\nc\n");
});

test("Ctrl+F7 and Ctrl+Shift+F7 go to the next and previous conflict, and Apply resolves once no marker is left", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await conflictTab(t, two);
  const mid = view.root.querySelectorAll<HTMLElement>(".merge-pane .cm-content")[1]!;
  const press = (shift: boolean) => {
    const e = new KeyboardEvent("keydown", { key: "F7", code: "F7", ctrlKey: true, shiftKey: shift, bubbles: true, cancelable: true });
    // As a browser reports it: happy-dom has AltGraph for every key.
    Object.defineProperty(e, "getModifierState", { value: () => false });
    return settled(() => mid.dispatchEvent(e));
  };
  assert.match(view.root.textContent!, /Conflict 1 of 2\./);
  // The banner is no live region: the status says each move and each side taken, once.
  assert.equal(view.root.querySelector(".merge-editor .banner")!.getAttribute("role"), null);
  const status = () => view.root.querySelector(".merge-editor [role=status]")!.textContent;
  await press(false);
  assert.match(view.root.textContent!, /Conflict 2 of 2\./);
  assert.equal(status(), "Conflict 2 of 2.");
  await press(false);
  assert.match(view.root.textContent!, /Conflict 1 of 2\./, "after the last comes the first");
  await press(true);
  assert.match(view.root.textContent!, /Conflict 2 of 2\./);
  assert.ok(view.root.querySelectorAll(".merge-block.is-current").length > 0);

  // The banner's buttons take a side for the current conflict, from the keyboard.
  const banner = (text: string) => [...view.root.querySelectorAll<HTMLButtonElement>(".banner button")].find((b) => b.textContent === text)!;
  await settled(() => banner("Take main").click());
  banner("Take main").focus();
  await settled(() => banner("Take main").click());
  assert.equal(bufferText(app), "a\nmine\nb\nm2\nc\n");
  assert.equal(status(), "Took main for conflict 1. No conflicts are left: Apply resolves the file.");
  // The bar under the editor says it too, for markers removed by hand, which say nothing as they go.
  assert.equal(view.root.querySelector(".conflict-bar .grow")!.textContent, "No conflict markers are left. Apply resolves the file.");
  // Its buttons gone with the last conflict, the focus goes on to Apply.
  await until(() => (document.activeElement as HTMLElement | null)?.textContent === "Apply");
  await settled(() => button(view.root, "Apply").click());
  await until(() => host.calls.some((c) => c.method === "vcs.resolve"));
  assert.equal(host.calls.find((c) => c.method === "vcs.resolve")!.params.take, undefined);
});

test("a side's name from the marker line shows its hidden characters spelled out", () => {
  const [h] = hunks("<<<<<<< main‮\na\n=======\nb\n>>>>>>> feature\n");
  assert.equal(sideName(h, "ours"), "main\\u{202e}");
  assert.equal(sideName(h, "theirs"), "feature");
  assert.equal(sideName(undefined, "theirs"), "theirs");
});

test("typing in the merge editor's result keeps the file's line endings", { timeout: 20000 }, async (t) => {
  const file = "a\r\n<<<<<<< HEAD\r\nmine\r\n=======\r\ntheirs\r\n>>>>>>> other\r\nlone\rcr and\nlf\r\n";
  const { app, view } = await conflictTab(t, file);
  const mid = EditorView.findFromDOM(view.root.querySelectorAll<HTMLElement>(".merge-pane .cm-editor")[1]!)!;
  mid.dispatch({ changes: { from: 0, insert: "Z" }, userEvent: "input.type" });
  assert.equal(bufferText(app), "Z" + file, "only the character typed changes");
});

test("in a file of mixed line endings the panes line up with the model's blocks", () => {
  const text = "a\r\nstray\nb\r\n<<<<<<< HEAD\r\nmine\r\n=======\r\ntheirs\nmore\r\n>>>>>>> other\r\nlone\rcr\r\nend\r\n";
  const p = panes(text);
  assert.equal(p.eol, "\r\n");
  const lines = (s: string) => s.split(p.eol);
  for (const s of p.segments) {
    const block = s.block === undefined ? undefined : hunks(text)[s.block]!;
    const mine = lines(p.left).slice(s.left.start - 1, s.left.start - 1 + s.left.count).join(p.eol);
    const theirs = lines(p.right).slice(s.right.start - 1, s.right.start - 1 + s.right.count).join(p.eol);
    if (block) {
      assert.equal(mine + p.eol, block.ours, "yours lines up with the block");
      assert.equal(theirs + p.eol, block.theirs, "theirs lines up with the block");
      assert.equal(lines(text)[s.mid.start - 1], "<<<<<<< HEAD", "the block starts on its marker in the result");
    }
  }
  const last = p.segments.at(-1)!;
  assert.equal(last.mid.start + last.mid.count - 1, lines(text).length - 1, "the result's lines are counted as its editor splits them");
});

test("a submodule both sides moved is resolved by keeping a side, not opened as a file", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a\n" });
  host.changes.set(p.id, [{ path: "mod", index: "U", worktree: "U", conflict: true }]);
  host.submodules.add("mod");
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: p.id, checkout: "" });
  await app.refreshStatus();
  const view = await mount(h(App.Provider, { value: app }, [h(ConflictTab, { tab: { kind: "conflict", checkout: "", path: "mod" } }), h(Dialogs, {})]));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await until(() => /moved this submodule/.test(view.root.textContent!));
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "Delete the file"));
  assert.equal(host.calls.some((c) => c.method === "files.read"), false, "a submodule is not read as a file");
  await settled(() => button(view.root, "Keep their side").click());
  await until(() => host.calls.some((c) => c.method === "vcs.resolve"));
  assert.equal(host.calls.find((c) => c.method === "vcs.resolve")!.params.take, "theirs");
});

test("resolving a file opens the next conflicting one, and says when none is left", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await conflictTab(t, "<<<<<<< HEAD\nmine\n=======\nyours\n>>>>>>> other\n");
  host.changes.set(app.state.projectId!, [
    { path: "a.txt", index: "U", worktree: "U", conflict: true },
    { path: "b.txt", index: "U", worktree: "U", conflict: true },
  ]);
  await app.refreshStatus();
  await settled(() => button(view.root, "Take other whole...").click());
  await settled(() => button(view.root.querySelector("[role=dialog]")!, "Take other").click());
  await until(() => app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "conflict" && x.path === "b.txt")));
  assert.equal(app.state.toast?.text, "Resolved a.txt. Next: b.txt.");
});

test("the sides are named by branch or commit from what is under way, a rebase's the other way round", () => {
  const h = hunks("<<<<<<< HEAD\na\n=======\nb\n>>>>>>> 3f9c1a2 (Read the field)\n")[0];
  assert.deepEqual(sidesOf({ branch: "main", mergeMessage: "Merge branch 'readme'", operation: "merge" }, h), { ours: "main", theirs: "readme" });
  assert.deepEqual(sidesOf({ branch: "main", mergeMessage: "Merge branch 'main' of origin", operation: "merge" }, h), { ours: "main", theirs: "origin/main" });
  assert.deepEqual(sidesOf({ branch: "main", mergeMessage: "Merge branch 'main' of github.com:acme/orchard", operation: "merge" }, h), { ours: "main", theirs: "main from github.com:acme/orchard" });
  assert.deepEqual(sidesOf({ branch: "main", operation: "cherry-pick", progress: { commit: "3f9c1a2b77e0" } }, h), { ours: "main", theirs: "commit 3f9c1a2b" });
  const rebase = sidesOf({ branch: "", operation: "rebase", progress: { commit: "3f9c1a2b77e0" } }, h);
  assert.deepEqual([rebase.ours, rebase.theirs], ["the new base", "your commit 3f9c1a2b"]);
  assert.match(rebase.note!, /replays your commits/);
  // A shelf put back three ways, and a stash, by git's labels for them; under a merge those labels are only names.
  const labelled = (ours: string, theirs: string) => hunks(`<<<<<<< ${ours}\na\n=======\nb\n>>>>>>> ${theirs}\n`)[0];
  assert.deepEqual(sidesOf({ branch: "main" }, labelled("ours", "theirs")), { ours: "your files", theirs: "the shelf" });
  assert.deepEqual(sidesOf({ branch: "main" }, labelled("Updated upstream", "Stashed changes")), { ours: "your files", theirs: "the stash" });
  assert.deepEqual(sidesOf({ branch: "main", mergeMessage: "Merge branch 'side'", operation: "merge" }, labelled("ours", "theirs")), { ours: "main", theirs: "side" });
  // Nothing under way: the branch, and what the marker names, never git's HEAD.
  assert.deepEqual(sidesOf({ branch: "" }, h), { ours: "your side", theirs: "3f9c1a2 (Read the field)" });
});

test("a merge's conflict names the branch checked out and the branch merged in, not yours and theirs", { timeout: 20000 }, async (t) => {
  const { view } = await conflictTab(t, two, (host) => (host.merging = "Merge branch 'readme'"));
  assert.deepEqual([...view.root.querySelectorAll(".merge-title")].map((x) => x.textContent), ["main", "Result, editable", "readme"]);
  assert.ok(button(view.root, "Take readme") && button(view.root, "Take main"));
  assert.ok(view.root.querySelector('[aria-label="Take readme for conflict 2"]'), "the gutter names the branch too");
  assert.match(view.root.textContent!, /takes main \(»\), both \(\+\) or readme \(«\)/);
  await settled(() => button(view.root, "Take readme whole...").click());
  const dialog = view.root.querySelector("[role=dialog]")!;
  assert.match(dialog.textContent!, /Take a\.txt whole from readme\?/);
  assert.match(dialog.textContent!, /The changes to it from main are dropped/);
});

test("a rebase's conflict says which side is the new base and which the commit being replayed", { timeout: 20000 }, async (t) => {
  const { view } = await conflictTab(t, two, (host) => {
    host.operation = "rebase";
    host.progress = { commit: "9f3c1a2b77e0", subject: "Read the field", left: 1 };
  });
  assert.deepEqual([...view.root.querySelectorAll(".merge-title")].map((x) => x.textContent), ["The new base", "Result, editable", "Your commit 9f3c1a2b"]);
  assert.ok(button(view.root, "Take your commit 9f3c1a2b"));
  assert.match(view.root.querySelector(".merge-editor")!.textContent!, /A rebase replays your commits one at a time onto the new base/);
});

test("a shelf put back with conflicts names its sides your files and the shelf", { timeout: 20000 }, async (t) => {
  const { view } = await conflictTab(t, "a\n<<<<<<< ours\nmine\n=======\nshelved\n>>>>>>> theirs\nb\n");
  assert.deepEqual([...view.root.querySelectorAll(".merge-title")].map((x) => x.textContent), ["Your files", "Result, editable", "The shelf"]);
  assert.ok(button(view.root, "Take the shelf") && button(view.root, "Take your files"));
});
