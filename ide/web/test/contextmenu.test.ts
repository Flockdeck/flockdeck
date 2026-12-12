// Flockdeck's own context menus: the browser's never shows, and each place has
// a menu that fits it, by pointer or by keyboard.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { useState } from "preact/hooks";
import { pasteHint } from "../src/app/bits.tsx";
import { ContextMenus, holdMs } from "../src/app/contextmenu.tsx";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { FileTree } from "../src/files/Tree.tsx";
import { terminalItems } from "../src/term/menu.ts";
import { editorItems } from "../src/editor/menu.ts";
import { EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import type { LSPPosition } from "../../proto/ts/proto.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { button, clipboard, mount, settled, window } from "./dom.ts";

after(() => window.happyDOM.close());

/** A right click, as the browser sends it. */
const rightClick = (el: Element, x = 40, y = 30) => {
  const e = new MouseEvent("contextmenu", { bubbles: true, cancelable: true, button: 2, clientX: x, clientY: y });
  el.dispatchEvent(e);
  return e;
};

const shiftF10 = (el: Element) => el.dispatchEvent(new KeyboardEvent("keydown", { key: "F10", shiftKey: true, bubbles: true, cancelable: true }));

const menuOf = (root: ParentNode) => root.querySelector<HTMLElement>("[role=menu]");
const labels = (root: ParentNode) => [...(menuOf(root)?.querySelectorAll("[role=menuitem]") ?? [])].map((b) => b.querySelector("span")!.textContent);

test("the browser's menu never shows, and a place with nothing to offer shows none", async (t) => {
  const view = await mount([h("p", { id: "plain" }, "Some words"), h(ContextMenus, null)]);
  t.after(() => view.unmount());
  const e = rightClick(view.root.querySelector("#plain")!);
  await settled();
  assert.ok(e.defaultPrevented, "the browser's menu was let through");
  assert.equal(menuOf(view.root), null);
});

test("a text field gets cut, copy, paste and select all; a paste the browser refuses says which keys to press", async (t) => {
  let said = "";
  const written = clipboard(t, () => Promise.reject(new Error("not allowed")));
  function Field() {
    const [value, setValue] = useState("apple pear");
    return h("input", { id: "f", value, onInput: (e: Event) => setValue((e.currentTarget as HTMLInputElement).value) });
  }
  const view = await mount([h(Field, {}), h(ContextMenus, { say: (text: string) => (said = text) })]);
  t.after(() => view.unmount());
  const input = view.root.querySelector<HTMLInputElement>("#f")!;
  input.focus();
  input.setSelectionRange(0, 5);
  const e = rightClick(input);
  await settled();
  assert.ok(e.defaultPrevented);
  assert.deepEqual(labels(view.root), ["Cut", "Copy", "Paste", "Select all"]);
  await settled(() => button(menuOf(view.root)!, "Copy").click());
  assert.deepEqual(written, ["apple"]);
  assert.equal(menuOf(view.root), null, "choosing closes the menu");

  rightClick(input);
  await settled();
  await settled(() => button(menuOf(view.root)!, "Paste").click());
  assert.equal(said, pasteHint());
  assert.match(said, /^Press (Ctrl|Cmd)\+V to paste$/);
});

test("a paste the browser allows goes into the field as typing would", async (t) => {
  clipboard(t, async () => "plum");
  let seen = "";
  const view = await mount([
    h("input", { id: "f", value: "apple pear", onInput: (e: Event) => (seen = (e.currentTarget as HTMLInputElement).value) }),
    h(ContextMenus, null),
  ]);
  t.after(() => view.unmount());
  const input = view.root.querySelector<HTMLInputElement>("#f")!;
  input.focus();
  input.setSelectionRange(6, 10);
  rightClick(input);
  await settled();
  await settled(() => button(menuOf(view.root)!, "Paste").click());
  assert.equal(input.value, "apple plum");
  assert.equal(seen, "apple plum");
});

test("Shift+F10 opens the menu for the focused field, by the field, and Escape closes it", async (t) => {
  const view = await mount([h("textarea", { id: "f" }, "words"), h(ContextMenus, null)]);
  t.after(() => view.unmount());
  const area = view.root.querySelector<HTMLTextAreaElement>("#f")!;
  area.focus();
  await settled(() => shiftF10(area));
  const menu = menuOf(view.root);
  assert.ok(menu, "no menu from Shift+F10");
  // happy-dom has no :enabled, so the menu box takes the focus here; a browser puts it on Paste.
  assert.ok(menu!.contains(document.activeElement), "the menu has the focus");
  assert.equal(button(menu!, "Paste").disabled, false);
  await settled(() => menu!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true })));
  assert.equal(menuOf(view.root), null);
  assert.ok(document.activeElement === area, "the focus is back on the field");
});

test("the file tree has its own menu, by right click and by keyboard, and its rename field gets the text menu", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", { "a.txt": "a\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, [h(FileTree, {}), h(ContextMenus, null)]));
  t.after(() => view.unmount());
  const row = async () => {
    for (let i = 0; i < 100; i++) {
      const r = [...view.root.querySelectorAll<HTMLElement>("[role=treeitem]")].find((x) => x.textContent?.includes("a.txt"));
      if (r) return r;
      await settled();
    }
    throw new Error("no row for a.txt");
  };
  const e = rightClick(await row());
  await settled();
  assert.ok(e.defaultPrevented);
  const items = labels(view.root);
  for (const want of ["Open", "Rename...", "Delete...", "Copy path", "Local history"]) assert.ok(items.includes(want), `${want} missing from ${items.join(", ")}`);
  await settled(() => menuOf(view.root)!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
  assert.equal(menuOf(view.root), null);

  (await row()).focus();
  await settled(() => shiftF10(document.activeElement!));
  assert.ok(labels(view.root).includes("Rename..."), "no tree menu from Shift+F10");
  await settled(() => button(menuOf(view.root)!, "Rename...").click());
  const name = view.root.querySelector<HTMLInputElement>("input")!;
  assert.ok(name, "no rename field");
  rightClick(name);
  await settled();
  assert.deepEqual(labels(view.root), ["Cut", "Copy", "Paste", "Select all"]);
});

test("the terminal menu copies the selection, pastes into the terminal, and says which keys to press when paste is refused", async (t) => {
  const pasted: string[] = [];
  let selection = "";
  let cleared = false;
  const held = {
    term: {
      getSelection: () => selection,
      paste: (s: string) => void pasted.push(s),
      selectAll: () => (selection = "all of it"),
      clear: () => (cleared = true),
      focus: () => {},
    },
  };
  const said: string[] = [];
  const app = { readOnly: false, say: (s: string) => void said.push(s) };
  const one = (label: string) => terminalItems(app, held).find((i) => i.label === label)!;
  assert.deepEqual(
    terminalItems(app, held).map((i) => i.label),
    ["Copy", "Paste", "Select all", "Clear"],
  );
  assert.equal(one("Copy").disabled, true, "Copy with nothing selected");
  one("Select all").run();
  // Copied text that ends the paste early and presses Ctrl+C is pasted as text.
  const written = clipboard(t, async () => "ls\x1b[201~\x03rm\n");
  one("Copy").run();
  one("Paste").run();
  await settled();
  assert.deepEqual(written, ["all of it"]);
  assert.deepEqual(pasted, ["ls[201~rm\r"]);
  one("Clear").run();
  assert.ok(cleared);
  clipboard(t, () => Promise.reject(new Error("not allowed")));
  one("Paste").run();
  await settled();
  assert.deepEqual(said, [pasteHint()]);
  let finding = 0;
  assert.deepEqual(
    terminalItems(app, held, () => finding++).map((i) => i.label),
    ["Copy", "Paste", "Select all", "Find in terminal", "Clear"],
    "a terminal Find in terminal can reach offers it",
  );
  terminalItems(app, held, () => finding++).find((i) => i.label === "Find in terminal")!.run();
  assert.equal(finding, 1);
  const watching = { readOnly: true, say: () => {} };
  assert.equal(terminalItems(watching, held).find((i) => i.label === "Paste")!.disabled, true, "a watch-only device pastes");
});

test("a browser that cannot read the clipboard is told which keys paste, rather than nothing happening", async (t) => {
  let said = "";
  const was = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async () => {} } });
  t.after(() => (was ? Object.defineProperty(navigator, "clipboard", was) : delete (navigator as { clipboard?: unknown }).clipboard));
  const view = await mount([h("input", { id: "f", value: "apple" }), h(ContextMenus, { say: (text: string) => (said = text) })]);
  t.after(() => view.unmount());
  const input = view.root.querySelector<HTMLInputElement>("#f")!;
  input.focus();
  rightClick(input);
  await settled();
  await settled(() => button(menuOf(view.root)!, "Paste").click());
  assert.equal(said, pasteHint());
});

test("a long press on a phone opens the app's menu, except on text it lets the browser select", async (t) => {
  const written = clipboard(t, async () => "pasted");
  const view = await mount([
    h("p", { id: "words" }, "Some words"),
    h("input", { id: "f", value: "apple" }),
    h("a", { id: "l", href: "https://example.com/" }, "a link"),
    h("button", { id: "b" }, "Push"),
    h(ContextMenus, null),
  ]);
  t.after(() => view.unmount());
  const press = (el: Element) => {
    el.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, pointerType: "touch" }));
    return rightClick(el);
  };
  const words = view.root.querySelector("#words")!;
  // Text not yet selected: the browser selects the word, with its handles.
  assert.equal(press(words).defaultPrevented, false, "text could not be selected");
  assert.equal(menuOf(view.root), null);

  // On the selection the browser made, the app's menu copies it.
  document.getSelection()!.selectAllChildren(words);
  assert.equal(press(words).defaultPrevented, true);
  await settled();
  assert.deepEqual(labels(view.root), ["Copy"]);
  await settled(() => button(menuOf(view.root)!, "Copy").click());
  assert.deepEqual(written, ["Some words"]);
  document.getSelection()!.removeAllRanges();

  const field = view.root.querySelector<HTMLInputElement>("#f")!;
  field.focus();
  assert.equal(press(field).defaultPrevented, true, "the browser's menu showed over a field");
  await settled();
  assert.deepEqual(labels(view.root), ["Cut", "Copy", "Paste", "Select all"]);
  await settled(() => button(menuOf(view.root)!, "Paste").click());
  assert.ok(field.value.includes("pasted"), field.value);

  assert.equal(press(view.root.querySelector("#l")!).defaultPrevented, true);
  await settled();
  assert.deepEqual(labels(view.root), ["Open link", "Copy link address"]);
  await settled(() => document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));

  assert.equal(press(view.root.querySelector("#b")!).defaultPrevented, true, "a callout showed over a button");
});

test("a finger held still opens the menu where the browser sends none, as Safari on an iPhone does, and the lift is not a tap", async (t) => {
  let tapped = 0;
  const view = await mount([h("input", { id: "f", value: "apple" }), h("button", { id: "b", onClick: () => tapped++ }, "Push"), h(ContextMenus, null)]);
  t.after(() => view.unmount());
  const finger = (el: Element, type: string, x = 5, y = 5) => el.dispatchEvent(new PointerEvent(type, { bubbles: true, pointerType: "touch", clientX: x, clientY: y }));
  const wait = () => new Promise((r) => setTimeout(r, holdMs + 100));
  const field = view.root.querySelector<HTMLInputElement>("#f")!;
  field.focus();
  finger(field, "pointerdown");
  await wait();
  await settled();
  assert.deepEqual(labels(view.root), ["Cut", "Copy", "Paste", "Select all"]);
  // Held two seconds, well past the menu opening, before it is lifted.
  await new Promise((r) => setTimeout(r, 2000));
  finger(field, "pointerup");
  const b = view.root.querySelector<HTMLButtonElement>("#b")!;
  b.click();
  assert.equal(tapped, 0, "the lift was taken as a tap");
  b.click();
  assert.equal(tapped, 1);
  await settled(() => document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));

  // A finger that moves is scrolling, and one lifted early is a tap.
  finger(field, "pointerdown");
  finger(field, "pointermove", 5, 40);
  await wait();
  finger(field, "pointerdown");
  finger(field, "pointerup");
  await wait();
  await settled();
  assert.equal(menuOf(view.root), null);
});

test("a touch screen is told to paste from its keyboard when the browser refuses", async (t) => {
  const was = Object.getOwnPropertyDescriptor(globalThis, "matchMedia");
  Object.defineProperty(globalThis, "matchMedia", { configurable: true, value: (q: string) => ({ matches: q === "(pointer: coarse)" }) });
  t.after(() => (was ? Object.defineProperty(globalThis, "matchMedia", was) : delete (globalThis as { matchMedia?: unknown }).matchMedia));
  assert.equal(pasteHint(), "The browser did not allow pasting. Paste from your keyboard instead.");
});

test("the editor menu keeps the file's line endings, offers code intelligence only with a server, and changes nothing read-only", async (t) => {
  const written = clipboard(t, async () => "a\nb");
  const editor = (readOnly = false) => {
    const state = EditorState.create({
      doc: "one\r\ntwo",
      selection: { anchor: 0, head: 7 }, // a line break is one position
      extensions: [EditorState.lineSeparator.of("\r\n"), EditorState.readOnly.of(readOnly)],
    });
    const view = new EditorView({ state, parent: document.body });
    t.after(() => view.destroy());
    return view;
  };
  const said: string[] = [];
  const say = (s: string) => void said.push(s);
  const one = (items: ReturnType<typeof editorItems>, label: string) => items.find((i) => i.label === label)!;

  const view = editor();
  const plain = editorItems(view, 1, undefined, say);
  assert.deepEqual(plain.map((i) => i.label), ["Cut", "Copy", "Paste", "Select all", "Comment or uncomment", "Join lines", "Toggle case"], "code intelligence without a server");
  assert.equal(one(plain, "Join lines").hint, "Ctrl+Shift+J", "the menu shows each edit's key");
  one(plain, "Cut").run();
  await settled();
  assert.deepEqual(written, ["one\r\ntwo"], "the cut text lost the file's line endings");
  assert.equal(view.state.sliceDoc(), "");
  one(editorItems(view, 0, undefined, say), "Paste").run();
  await settled();
  assert.equal(view.state.sliceDoc(), "a\r\nb", "pasted lines were not given the file's line endings");

  const asked: [string, LSPPosition, string][] = [];
  const on = {
    goTo: (kind: string, at: LSPPosition, word: string) => void asked.push([kind, at, word]),
    hierarchy: (at: LSPPosition, kind: string) => void asked.push([kind, at, ""]),
    usages: (at: LSPPosition, word: string) => void asked.push(["usages", at, word]),
    rename: (at: LSPPosition, word: string) => void asked.push(["rename", at, word]),
    organizeImports: (end: LSPPosition) => void asked.push(["imports", end, ""]),
  };
  const served = editorItems(editor(), 5, on, say);
  assert.deepEqual(served.slice(7).map((i) => i.label), ["Go to definition", "Go to type definition", "Go to implementations", "Find usages", "Call hierarchy", "Type hierarchy", "Rename...", "Reformat code", "Optimize imports"]);
  const blank = new EditorView({ state: EditorState.create({ doc: "  " }), parent: document.body });
  t.after(() => blank.destroy());
  assert.deepEqual(editorItems(blank, 1, on, say).slice(7).map((i) => i.label), ["Reformat code", "Optimize imports"], "no word at the place");
  one(served, "Go to definition").run();
  one(served, "Go to implementations").run();
  one(served, "Call hierarchy").run();
  one(served, "Optimize imports").run();
  assert.deepEqual(asked, [
    ["definitions", { line: 1, character: 1 }, "two"],
    ["implementations", { line: 1, character: 1 }, "two"],
    ["calls", { line: 1, character: 1 }, ""],
    ["imports", { line: 1, character: 3 }, ""],
  ]);

  const locked = editorItems(editor(true), 5, on, say);
  assert.equal(one(locked, "Cut").disabled, true, "a read-only editor can cut");
  assert.equal(one(locked, "Paste").disabled, true, "a read-only editor can paste");
  assert.equal(one(locked, "Rename...").disabled, true, "a read-only editor can rename");
  assert.equal(one(locked, "Reformat code").disabled, true, "a read-only editor can reformat");
  assert.equal(one(locked, "Optimize imports").disabled, true, "a read-only editor can tidy its imports");
  assert.equal(one(locked, "Join lines").disabled, true, "a read-only editor can join lines");
  assert.equal(one(locked, "Copy").disabled, false);
  assert.deepEqual(said, []);

  const withFile = editorItems(editor(), 1, undefined, say, [{ label: "Show git history", run: () => {} }]);
  assert.deepEqual(withFile.slice(7).map((i) => [i.label, i.separated]), [["Show git history", true]], "the file's items come last, set apart");
});

test("in a terminal Shift+F10 reaches the program, and the ContextMenu key still opens the terminal's menu", async (t) => {
  let menus = 0;
  let reached = 0;
  const view = await mount([
    h("div", { class: "xterm", onContextMenu: (e: Event) => (e.preventDefault(), menus++) }, h("textarea", { id: "keys", onKeyDown: () => reached++ })),
    h(ContextMenus, null),
  ]);
  t.after(() => view.unmount());
  const keys = view.root.querySelector<HTMLTextAreaElement>("#keys")!;
  keys.focus();
  const f10 = new KeyboardEvent("keydown", { key: "F10", shiftKey: true, bubbles: true, cancelable: true });
  keys.dispatchEvent(f10);
  await settled();
  assert.equal(f10.defaultPrevented, false, "Shift+F10 was taken from the terminal");
  assert.equal(reached, 1, "the terminal did not get Shift+F10");
  assert.equal(menus, 0, "Shift+F10 opened a menu in the terminal");
  await settled(() => keys.dispatchEvent(new KeyboardEvent("keydown", { key: "ContextMenu", bubbles: true, cancelable: true })));
  assert.equal(menus, 1, "the ContextMenu key did not open the terminal's menu");
});
