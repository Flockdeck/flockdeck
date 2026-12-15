// Replace in files: what is picked, and the tab that previews and replaces.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { ReplacePreview } from "../../proto/ts/proto.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { fileKey } from "../src/files/buffers.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { picksOf } from "../src/search/picks.ts";
import { ReplaceTab } from "../src/search/Replace.tsx";
import { button, mount, settled, until, isOff } from "./dom.ts";

test("the matches picked are all but those taken out, in files with no unsaved edits", () => {
  const m = { line: 1, col: 1, before: "", text: "a", after: "", with: "b" };
  const preview: ReplacePreview = {
    files: [
      { path: "a.ts", version: "1", matches: [m, m, m] },
      { path: "b.ts", version: "2", matches: [m] },
      { path: "c.ts", version: "3", matches: [m] },
    ],
    truncated: false,
  };
  assert.deepEqual(picksOf(preview, new Set(["a.ts#1", "b.ts#0"]), new Set(["c.ts"])), [{ path: "a.ts", version: "1", matches: [0, 2] }]);
});

function type(root: HTMLElement, label: string, text: string) {
  const id = [...root.querySelectorAll("label")].find((l) => l.textContent === label)!.getAttribute("for")!;
  const field = [...root.querySelectorAll("input")].find((x) => x.id === id) as HTMLInputElement;
  field.value = text;
  field.dispatchEvent(new Event("input", { bubbles: true }));
}

test("Replace in files replaces the picked matches, and leaves a file changed since and one with unsaved edits", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "old x old\n", "b.ts": "old\n", "c.ts": "old\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const open = { projectId: p.id, checkout: "", path: "c.ts" };
  await app.buffers.open(open);
  app.buffers.edit(fileKey(open), "old, edited\n");

  const view = await mount(h(App.Provider, { value: app }, h(ReplaceTab, { tab: { kind: "replace", query: "old" } })));
  t.after(() => view.unmount());
  await settled(() => type(view.root, "Replace with", "new"));
  await settled(() => button(view.root, "Preview").click());
  await until(() => view.root.textContent!.includes("4 matches in 3 files"));
  assert.match(view.root.textContent!, /Unsaved edits in the editor/);
  // A screen reader hears what the preview found, and each match is named with its file.
  const status = () => view.root.querySelector("[role=status]")!.textContent;
  assert.ok(status() === "4 matches in 3 files.", status()!);
  assert.ok(view.root.querySelector(".replace-match label")!.textContent === "Line 1 of a.ts");

  // The first match in a.ts is taken out.
  const first = view.root.querySelector(".replace-file .replace-match input") as HTMLInputElement;
  await settled(() => first.click());
  host.touch(p.id, "b.ts", "old, changed\n");
  const replace = button(view.root, "Replace 2");
  replace.focus();
  await settled(() => replace.click());
  await until(() => !!view.root.querySelector(".replace-outcome"));
  // The button went with the preview, and the focus went to what was done.
  await until(() => document.activeElement === view.root.querySelector(".replace-outcome"));

  assert.equal(host.files.get(p.id)!.get("a.ts")!.text, "old x new\n");
  assert.equal(host.files.get(p.id)!.get("b.ts")!.text, "old, changed\n");
  assert.equal(host.files.get(p.id)!.get("c.ts")!.text, "old\n");
  const said = view.root.querySelector(".replace-outcome")!.textContent!;
  assert.match(said, /Replaced 1 match in 1 file\./);
  assert.match(said, /b\.ts: it changed since the preview/);
  assert.match(said, /unsaved edits in the editor:c\.ts/);
  assert.ok(status() === "Replaced 1 match in 1 file. 2 files left as they were.", status()!);
});

test("a preview is not replaced once the search has changed since", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", { "a.ts": "old\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(ReplaceTab, { tab: { kind: "replace", query: "old" } })));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Preview").click());
  await until(() => view.root.textContent!.includes("1 match in 1 file"));
  assert.ok(!isOff(button(view.root, "Replace 1")));
  await settled(() => type(view.root, "Replace with", "new"));
  assert.ok(isOff(button(view.root, "Replace 1")));
  // A new file mask is a new search too, and the preview reads only its files.
  await settled(() => button(view.root, "Preview").click());
  await until(() => !isOff(button(view.root, "Replace 1")));
  await settled(() => type(view.root, "File mask, such as *.go, !vendor/ (! leaves files out)", "*.ts"));
  assert.ok(isOff(button(view.root, "Replace 1")));
  await settled(() => button(view.root, "Preview").click());
  await until(() => host.calls.findLast((c) => c.method === "files.replacePreview")?.params.mask === "*.ts");
});

test("Undo replace puts back each file still as the replace left it, and says which it left", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "old\n", "b.ts": "old\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(ReplaceTab, { tab: { kind: "replace", query: "old" } })));
  t.after(() => view.unmount());
  await settled(() => type(view.root, "Replace with", "new"));
  await settled(() => button(view.root, "Preview").click());
  await until(() => view.root.textContent!.includes("2 matches in 2 files"));
  await settled(() => button(view.root, "Replace 2").click());
  await until(() => view.root.textContent!.includes("Undo replace"));
  // Something writes b.ts after the replace, from a terminal say, so local
  // history never sees it: undo still leaves it alone.
  host.touch(p.id, "b.ts", "new, then edited\n");

  const undo = button(view.root, "Undo replace");
  undo.focus();
  await settled(() => undo.click());
  await until(() => /Put back 1 file\./.test(view.root.textContent!));
  assert.equal(host.files.get(p.id)!.get("a.ts")!.text, "old\n");
  assert.equal(host.files.get(p.id)!.get("b.ts")!.text, "new, then edited\n");
  assert.match(view.root.querySelector(".replace-outcome")!.textContent!, /b\.ts: it changed since the replace/);
  assert.equal(view.root.textContent!.includes("Undo replace"), false, "a replace is undone once");
  await until(() => document.activeElement === view.root.querySelector(".replace-outcome"));
});

test("a replace writes where its preview was made, though the window moved to another project since", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "old\n" });
  const q = host.addProject("grove", "/work/grove", { "a.ts": "old\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.switchProject(p.id);
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(ReplaceTab, { tab: { kind: "replace", query: "old" } })));
  t.after(() => view.unmount());
  await settled(() => type(view.root, "Replace with", "new"));
  await settled(() => button(view.root, "Preview").click());
  await until(() => view.root.textContent!.includes("1 match in 1 file"));
  app.switchProject(q.id);
  await settled();
  await settled(() => button(view.root, "Replace 1").click());
  await until(() => view.root.textContent!.includes("Undo replace"));
  assert.equal(host.files.get(p.id)!.get("a.ts")!.text, "new\n");
  assert.equal(host.files.get(q.id)!.get("a.ts")!.text, "old\n");
  await settled(() => button(view.root, "Undo replace").click());
  await until(() => /Put back 1 file\./.test(view.root.textContent!));
  assert.equal(host.files.get(p.id)!.get("a.ts")!.text, "old\n");
});

test("Replace in files says where it looks: the project, or a session's worktree, and what it leaves out", { timeout: 20000 }, async (t) => {
  const { scopeText, leftOut } = await import("../src/search/scope.ts");
  const project = { name: "orchard" };
  assert.equal(scopeText(project, "", [], undefined), `In orchard. ${leftOut}`);
  const repos = [{ path: "api" }, { path: "web" }] as unknown as Parameters<typeof scopeText>[3];
  assert.equal(scopeText(project, "", [], repos), `In orchard, all 2 repositories. ${leftOut}`);
  assert.equal(scopeText(project, "/work/orchard-moves", [{ name: "Moves", checkout: "/work/orchard-moves" }], undefined), `In the worktree orchard-moves, where Moves works, not the project folder. ${leftOut}`);

  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "old\n" });
  host.addSession(p.id, "Moves", { checkout: "/work/orchard-moves" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await settled(() => app.switchProject(p.id));
  await until(() => (app.state.sessions?.length ?? 0) > 0);
  app.setCheckout("/work/orchard-moves");
  const view = await mount(h(App.Provider, { value: app }, h(ReplaceTab, { tab: { kind: "replace", query: "old" } })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelector(".replace-scope")?.textContent === `In the worktree orchard-moves, where Moves works, not the project folder. ${leftOut}`);
});
