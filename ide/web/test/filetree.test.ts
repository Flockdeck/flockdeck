// The file tree's copy, paste, duplicate, drag to move, moves with the
// language servers' import edits, and new files from templates.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { ContextMenus } from "../src/app/contextmenu.tsx";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { FileTree } from "../src/files/Tree.tsx";
import { CommandBox } from "../src/search/CommandBox.tsx";
import { folderMask } from "../src/search/mask.ts";
import { MaxMaskBytes } from "../../proto/ts/proto.ts";
import { tabMenu } from "../src/app/TabStrip.tsx";
import { copyName, droppable, folderPath, treeCopyKey } from "../src/files/ops.ts";
import { fileName, goPackage, starters } from "../src/files/newfile.ts";
import { templateText } from "../src/templates/model.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { HostError } from "../src/net/transport.ts";
import { button, mount, settled, until } from "./dom.ts";
import { measureAsync } from "./renders.ts";

async function setup(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard", { "a.txt": "a\n", "lib/b.ts": "import './a'\n", "main.ts": "import './lib/b'\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: project.id, checkout: "" });
  const view = await mount(h(App.Provider, { value: app }, [h(FileTree, {}), h(ContextMenus, null), h(Dialogs, {})]));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  const file = (path: string) => host.files.get(project.id)!.get(path)?.text;
  return { host, app, view, file };
}

const sent = (host: FakeHost, method: string) => host.calls.filter((c) => c.method === method).map((c) => c.params);
const menu = (root: HTMLElement) => root.querySelector<HTMLElement>("[role=menu]")!;
const dialog = (root: HTMLElement) => root.querySelector<HTMLElement>('[role="dialog"]')!;

async function row(root: HTMLElement, name: string): Promise<HTMLElement> {
  await until(() => [...root.querySelectorAll<HTMLElement>("[role=treeitem]")].some((x) => x.querySelector(".tree-name")?.textContent?.startsWith(name)));
  return [...root.querySelectorAll<HTMLElement>("[role=treeitem]")].find((x) => x.querySelector(".tree-name")?.textContent?.startsWith(name))!;
}

async function choose(root: HTMLElement, name: string, item: string) {
  (await row(root, name)).dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, button: 2, clientX: 40, clientY: 30 }));
  await settled();
  const found = [...menu(root).querySelectorAll<HTMLButtonElement>("[role=menuitem]")].find((b) => b.querySelector("span")?.textContent === item);
  assert.ok(found, `no ${item} in the menu`);
  await settled(() => found.click());
}

const key = (el: Element, k: string) => el.dispatchEvent(new KeyboardEvent("keydown", { key: k, ctrlKey: true, bubbles: true, cancelable: true }));

/** A drag of the row from to the row to, with the data a browser carries between them. */
async function drag(from: HTMLElement, to: HTMLElement) {
  const data = new Map<string, string>();
  const dataTransfer = {
    setData: (type: string, v: string) => void data.set(type, v),
    getData: (type: string) => data.get(type) ?? "",
    get types() {
      return [...data.keys()];
    },
    effectAllowed: "",
    dropEffect: "",
  };
  const fire = (el: Element, type: string) => el.dispatchEvent(Object.assign(new Event(type, { bubbles: true, cancelable: true }), { dataTransfer }));
  await settled(() => fire(from, "dragstart"));
  await settled(() => fire(to, "dragover"));
  await settled(() => fire(to, "drop"));
}

test("a copy's name is free in its folder, and keeps its extension", () => {
  assert.equal(copyName("a.txt", ["b.txt"]), "a.txt");
  assert.equal(copyName("a.txt", ["a.txt"]), "a copy.txt");
  assert.equal(copyName("a.txt", ["a.txt", "a copy.txt"]), "a copy 2.txt");
  assert.equal(copyName("a.txt", [], true), "a copy.txt", "a duplicate is never the same name");
  assert.equal(copyName(".env", [".env"]), ".env copy");
  assert.equal(copyName("lib", ["lib"]), "lib copy");
});

test("Ctrl copies, pastes and duplicates in the tree, and Cmd does on a Mac", () => {
  const k = (key: string, mods: Partial<KeyboardEvent> = {}) => ({ key, ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, ...mods });
  assert.equal(treeCopyKey(k("c", { ctrlKey: true }), false), "copy");
  assert.equal(treeCopyKey(k("V", { ctrlKey: true }), false), "paste");
  assert.equal(treeCopyKey(k("d", { metaKey: true }), true), "duplicate");
  assert.equal(treeCopyKey(k("c", { metaKey: true }), false), undefined);
  assert.equal(treeCopyKey(k("c", { ctrlKey: true }), true), undefined);
  assert.equal(treeCopyKey(k("c", { ctrlKey: true, shiftKey: true }), false), undefined);
  assert.equal(treeCopyKey(k("x", { ctrlKey: true }), false), undefined);
});

test("a row is not dropped where it is, nor into itself", () => {
  assert.ok(droppable("lib/b.ts", ""));
  assert.ok(!droppable("lib/b.ts", "lib"));
  assert.ok(!droppable("lib", "lib/inner"));
  assert.ok(!droppable("lib", "lib"));
});

test("a new file starts with a package named for its folder, a test, a module or a live template", () => {
  assert.equal(goPackage("internal/files"), "files");
  assert.equal(goPackage("my-tool"), "mytool");
  assert.equal(goPackage(""), "main");
  assert.equal(goPackage("2d"), "main");
  const [go, test, ts, mine] = starters([{ abbr: "hdr", language: "go", description: "", body: "// ${1:Name} does it.\n${}" }]);
  assert.equal(fileName("parse", test!), "parse_test.go");
  assert.equal(fileName("parse.go", test!), "parse_test.go");
  assert.equal(fileName("x.go", go!), "x.go");
  assert.equal(go!.text("x.go", "files"), "package files\n");
  assert.match(test!.text("parse_test.go", "files"), /^package files\n\nimport "testing"\n\nfunc TestParse\(t \*testing\.T\) \{\n\}\n$/);
  assert.equal(ts!.text("m.ts", "x"), "export {};\n");
  assert.equal(mine!.text("h.go", "files"), "package files\n\n// Name does it.\n");
  assert.equal(templateText("for ${1:i} := range ${2} {\n\t${}\n}"), "for i := range  {\n\t\n}");
});

test("Copy then Paste puts a copy in the folder chosen, and Ctrl+D duplicates beside it", { timeout: 20000 }, async (t) => {
  const { host, view, file } = await setup(t);
  await choose(view.root, "a.txt", "Copy");
  await choose(view.root, "lib", "Paste a.txt");
  await until(() => file("lib/a.txt") === "a\n");
  await settled(() => key(view.root.querySelector("[role=treeitem]")!, "v"));
  await until(() => sent(host, "files.copy").length === 2);
  assert.deepEqual(sent(host, "files.copy").at(-1)!.to, "a copy.txt", "pasting at the top, where a.txt is, takes a new name");
  await settled(() => key(view.root.querySelector<HTMLElement>("[role=treeitem][data-path='a.txt']")!, "d"));
  await until(() => file("a copy 2.txt") === "a\n");
});

test("a move shows the language server's edits first, saves them, then moves and tells the servers", { timeout: 20000 }, async (t) => {
  const { host, view, file } = await setup(t);
  host.moveEdits = {
    title: "Move lib/b.ts to lib/c.ts",
    files: [{ path: "main.ts", edits: [{ range: { start: { line: 0, character: 8 }, end: { line: 0, character: 15 } }, newText: "./lib/c" }] }],
  };
  await choose(view.root, "lib", "Rename...");
  const field = view.root.querySelector<HTMLInputElement>("input")!;
  field.value = "src";
  await settled(() => field.dispatchEvent(new Event("input", { bubbles: true })));
  await settled(() => field.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true })));
  await until(() => !!dialog(view.root)?.textContent?.includes("Move lib/b.ts to lib/c.ts"));
  assert.equal(sent(host, "files.rename").length, 0, "nothing moves before the edits are seen");
  await settled(() => button(dialog(view.root), "Move").click());
  await until(() => file("src/b.ts") !== undefined);
  assert.equal(file("main.ts"), "import './lib/c'\n");
  const order = host.calls.map((c) => c.method).filter((m) => m === "files.write" || m === "files.rename" || m === "lsp.moved");
  assert.deepEqual(order, ["files.write", "files.rename", "lsp.moved"], "the edits are saved first, so local history keeps the version before");
});

test("a move whose edits are refused asks before moving without them, and a drag moves into a folder", { timeout: 20000 }, async (t) => {
  const { host, view, file } = await setup(t);
  host.moveEdits = new HostError("invalid", "the edits would change files outside the checkout");
  await drag(await row(view.root, "a.txt"), await row(view.root, "lib"));
  await until(() => !!dialog(view.root)?.textContent?.includes("cannot be updated. The edits would change files outside the checkout. Move it"));
  assert.equal(file("lib/a.txt"), undefined);
  await settled(() => button(dialog(view.root), "Move").click());
  await until(() => file("lib/a.txt") === "a\n");
  assert.equal(file("a.txt"), undefined);

  host.moveEdits = undefined;
  await settled(async () => (await row(view.root, "lib")).click());
  await drag(await row(view.root, "main.ts"), await row(view.root, "b.ts"));
  await until(() => file("lib/main.ts") !== undefined);
  assert.equal(dialog(view.root), null, "with no edits to make, the move is made at once");
});

test("Rename file on an editor tab moves the file in its folder, with the server's edits, and the tab follows", { timeout: 20000 }, async (t) => {
  const { host, app, view, file } = await setup(t);
  app.open({ kind: "file", path: "lib/b.ts", checkout: "" });
  host.moveEdits = {
    title: "Move lib/b.ts to lib/c.ts",
    files: [{ path: "main.ts", edits: [{ range: { start: { line: 0, character: 8 }, end: { line: 0, character: 15 } }, newText: "./lib/c" }] }],
  };
  const tab = app.activeTab()!;
  await settled(() => tabMenu(app, tab, [tab]).find((m) => m.label === "Rename file...")!.run());
  const field = dialog(view.root).querySelector<HTMLInputElement>("input")!;
  assert.equal(field.value, "b.ts");
  field.value = "c/d.ts";
  await settled(() => field.dispatchEvent(new Event("input", { bubbles: true })));
  await settled(() => button(dialog(view.root), "Rename").click());
  assert.ok(dialog(view.root).textContent!.includes("A name cannot contain / or \\"), "a name, not a path");
  field.value = "c.ts";
  await settled(() => field.dispatchEvent(new Event("input", { bubbles: true })));
  await settled(() => button(dialog(view.root), "Rename").click());
  await until(() => !!dialog(view.root)?.textContent?.includes("Move lib/b.ts to lib/c.ts"));
  await settled(() => button(dialog(view.root), "Move").click());
  await until(() => file("lib/c.ts") !== undefined);
  assert.equal(file("main.ts"), "import './lib/c'\n");
  assert.equal(file("lib/b.ts"), undefined);
  assert.deepEqual(app.activeTab(), { kind: "file", path: "lib/c.ts", checkout: "" });
});

test("Move to... moves a row into a folder typed as a path, for a touch screen, where rows are not dragged", { timeout: 20000 }, async (t) => {
  const { view, file } = await setup(t);
  await choose(view.root, "a.txt", "Move to...");
  const field = dialog(view.root).querySelector<HTMLInputElement>("input")!;
  assert.equal(field.value, "/");
  for (const [typed, error] of [["../x", "That is not a folder in the project"], ["lib\\x", "Use / between folders"]]) {
    field.value = typed!;
    await settled(() => field.dispatchEvent(new Event("input", { bubbles: true })));
    await settled(() => button(dialog(view.root), "Move").click());
    assert.ok(dialog(view.root).textContent!.includes(error!), typed);
  }
  field.value = "/lib/";
  await settled(() => field.dispatchEvent(new Event("input", { bubbles: true })));
  await settled(() => button(dialog(view.root), "Move").click());
  await until(() => file("lib/a.txt") === "a\n");
  assert.equal(file("a.txt"), undefined);
  // The focus goes to the moved row, not the page.
  await until(() => (document.activeElement as HTMLElement | null)?.dataset.path === "lib/a.txt");
  assert.deepEqual([folderPath(""), folderPath(" / "), folderPath("a/./b")], [{ dir: "" }, { dir: "" }, { error: "That is not a folder in the project" }]);
});

test("New file from a template makes a Go test file in the folder, with its package", { timeout: 20000 }, async (t) => {
  const { view, file } = await setup(t);
  await choose(view.root, "lib", "New file from a template...");
  await until(() => !!dialog(view.root));
  const select = dialog(view.root).querySelector<HTMLSelectElement>("select")!;
  select.value = "goTest";
  await settled(() => select.dispatchEvent(new Event("input", { bubbles: true })));
  const name = dialog(view.root).querySelector<HTMLInputElement>("input")!;
  name.value = "parse";
  await settled(() => name.dispatchEvent(new Event("input", { bubbles: true })));
  assert.ok(dialog(view.root).textContent!.includes("Creates lib/parse_test.go."));
  await settled(() => button(dialog(view.root), "Create").click());
  await until(() => file("lib/parse_test.go") !== undefined);
  assert.match(file("lib/parse_test.go")!, /^package lib\n\nimport "testing"\n\nfunc TestParse/);
});

test("a burst of changes on disk reads each open folder at most twice and redraws only the rows that changed", { timeout: 60000 }, async (t) => {
  const host = new FakeHost();
  const files: Record<string, string> = {};
  for (let d = 0; d < 3; d++) for (let f = 0; f < 20; f++) files[`d${d}/f${f}.ts`] = "x\n";
  const project = host.addProject("orchard", "/work/orchard", files);
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: project.id, checkout: "" });
  const view = await mount(h(App.Provider, { value: app }, h(FileTree, {})));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  for (let d = 0; d < 3; d++) {
    const folder = await row(view.root, `d${d}`);
    await settled(() => folder.click());
    await until(() => !!view.root.querySelector(`[data-path="d${d}/f19.ts"]`));
  }
  await new Promise((r) => setTimeout(r, 300));
  const reads = () => host.calls.filter((c) => c.method === "files.tree").length;
  const before = reads();
  const drawn = await measureAsync("10 changes on disk with 4 folders open", async () => {
    for (let i = 0; i < 10; i++) host.touch(project.id, `d0/f${i}.ts`, "longer\n");
    await new Promise((r) => setTimeout(r, 600));
    await settled();
  });
  // Before, each change read all four folders and drew all 60 rows again.
  assert.ok(reads() - before <= 2 * 4, `${reads() - before} folder reads for 10 changes`);
  assert.equal(drawn.get("FileLine") ?? 0, 10, "only the ten files whose size changed are drawn again");
});

test("Find in folder opens Find in files on the folder's files, and leaves the project's kept mask be", { timeout: 20000 }, async (t) => {
  assert.equal(folderMask("lib"), "lib/");
  assert.equal(folderMask("/src/api/"), "src/api/");
  assert.equal(folderMask(""), undefined, "the top is every file, no mask");
  assert.equal(folderMask("a,b"), undefined, "a comma would split the mask");
  assert.equal(folderMask("!x"), undefined, "a leading ! would leave the folder out");
  assert.equal(folderMask("logs[1]"), undefined, "[ ] would be a class of characters");
  assert.equal(folderMask("x".repeat(MaxMaskBytes)), undefined);

  const { app, view } = await setup(t);
  app.storage.setItem(`flockdeck.searchMask.${app.state.projectId}`, "*.go");
  await choose(view.root, "lib", "Find in folder...");
  assert.deepEqual(app.state.command, { chip: "Text in files", mask: "lib/" });
  const box = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => box.unmount());
  assert.equal(box.root.querySelector<HTMLInputElement>("input[aria-label='File mask']")!.value, "lib/");
  assert.equal(app.storage.getItem(`flockdeck.searchMask.${app.state.projectId}`), "*.go", "the kept mask is not changed until the field is");
});

test("a folder the host lists only part of ends in a note that is a treeitem at its level, which the arrow keys pass by", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.treeLimit = 2;
  const project = host.addProject("orchard", "/work/orchard", { "a.ts": "", "b.ts": "", "c.ts": "" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: project.id, checkout: "" });
  const view = await mount(h(App.Provider, { value: app }, h(FileTree, {})));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await until(() => !!view.root.querySelector(".tree-note"));
  const note = view.root.querySelector<HTMLElement>(".tree-note")!;
  assert.equal(note.getAttribute("role"), "treeitem");
  assert.equal(note.getAttribute("aria-level"), (await row(view.root, "b.ts")).getAttribute("aria-level"));
  assert.equal(note.getAttribute("aria-disabled"), "true");
  assert.match(note.textContent!, /more entries than the tree lists/);
  assert.ok(view.root.querySelector('[data-path="c.ts"]') === null);
  assert.ok(!note.matches(".tree-row"), "the arrow keys move between rows, and it is not one");
});

test("a project whose folder was deleted says so in the tree, with what to do", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard", { "a.ts": "" });
  host.gone.add(project.id);
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: project.id, checkout: "" });
  const view = await mount(h(App.Provider, { value: app }, h(FileTree, {})));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await until(() => !!view.root.querySelector(".tree-note"));
  assert.equal(view.root.querySelector(".tree-note")!.textContent, "/work/orchard is not there any more. Put the folder back, or close the project from Projects.");
});

test("deleting a file says local history keeps it, and Undo writes it back; a folder points to local history", { timeout: 20000 }, async (t) => {
  const { host, app, view, file } = await setup(t);
  await choose(view.root, "a.txt", "Delete...");
  assert.match(dialog(view.root).textContent!, /Local history keeps it if it is text under 1 MB, and Undo brings it back\./);
  assert.ok(!dialog(view.root).textContent!.includes("git can restore it only if it was committed"));
  await settled(() => button(dialog(view.root), "Delete").click());
  await until(() => file("a.txt") === undefined && !!app.state.toast);
  const toast = () => app.state.toast as { text: string; action?: { label: string; run: () => void } };
  await until(() => toast().action?.label === "Undo");
  assert.equal(toast().text, "Deleted a.txt.");
  await settled(() => toast().action!.run());
  await until(() => file("a.txt") === "a\n");
  assert.equal(toast().text, "a.txt is back.");

  await choose(view.root, "lib", "Delete...");
  assert.match(dialog(view.root).textContent!, /Local history keeps each text file under 1 MB in it\./);
  await settled(() => button(dialog(view.root), "Delete").click());
  await until(() => toast().text === "Deleted lib.");
  assert.equal(toast().action?.label, "Local history");
  await settled(() => toast().action!.run());
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "folderHistory" && x.path === "lib")));
  assert.equal(sent(host, "files.delete").length, 2);
});
