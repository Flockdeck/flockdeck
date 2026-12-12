// Polish on the editor and terminal: Go to file ranks by word starts and puts
// recent files first, Find in files counts what it found, Replace in files
// opens a match's line, a tab strip too long for its group shows the rest,
// and a terminal zooms, copies and pastes, and takes the editor's colours.
import { button, mount, settled, until, window } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { rank } from "../src/search/search.ts";
import { CommandBox, matchCount } from "../src/search/CommandBox.tsx";
import { TabRow } from "../src/app/TabStrip.tsx";
import { moveToGroup, tabId, type Layout, type Tab } from "../src/app/layout.ts";
import { clipboardKey, zoomAfter, zoomMax, zoomMin, zoomsBy } from "../src/term/zoom.ts";
import { terminalTheme } from "../src/term/theme.ts";
import { terminalItems } from "../src/term/menu.ts";
import { MatchText } from "../src/search/MatchText.tsx";
import { actionFor } from "../src/app/shortcuts.ts";
import { comboLabel, refused } from "../src/settings/model.ts";

test("Go to file prefers letters that start words, and all in the file's name", () => {
  const got = rank("ctrl", ["src/catalog/rl.ts", "src/app/controller.ts", "docs/c/t/r/l.md"], (x) => x);
  assert.deepEqual(got.slice(0, 1), ["src/app/controller.ts"]);
  // Word starts: "fb" is FooBar.ts before fabric.ts.
  assert.deepEqual(rank("fb", ["web/fabric.ts", "web/FooBar.ts"], (x) => x), ["web/FooBar.ts", "web/fabric.ts"]);
  // Letters in the name beat letters spread over folders.
  assert.deepEqual(rank("abc", ["a/b/c.txt", "x/abacus-cart.ts"], (x) => x), ["x/abacus-cart.ts", "a/b/c.txt"]);
  // A boost orders matches alike, and does not lift a weak match over a strong one.
  const boost = (p: string) => (p === "b/main.go" ? 5 : 0);
  assert.deepEqual(rank("main", ["a/main.go", "b/main.go"], (x) => x, 50, boost), ["b/main.go", "a/main.go"]);
  assert.deepEqual(rank("main", ["a/main.go", "b/domain.go"], (x) => x, 50, (p) => (p === "b/domain.go" ? 5 : 0)), ["a/main.go", "b/domain.go"]);
});

test("Go to file lists the files seen last first, with nothing typed and among matches", { timeout: 30000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a/util.ts": "", "b/util.ts": "", "c.ts": "" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await settled(() => app.switchProject(p.id));
  app.nav.visited({ checkout: "", path: "b/util.ts" });
  app.store.set({ command: { chip: "Files" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  const rows = () => [...view.root.querySelectorAll(".command-row")].map((r) => r.textContent ?? "");
  const input = view.root.querySelector<HTMLInputElement>("input[role=combobox]")!;
  await settled(() => {
    input.value = "util";
    input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await until(() => rows().length === 2);
  assert.match(rows()[0]!, /util\.tsb$/, "the recent one first");
});

test("Find in files opens with Match case, Whole word and Regex as last left", { timeout: 30000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "run\n" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await settled(() => app.switchProject(p.id));
  app.store.set({ command: { chip: "Text in files" } });
  const box = (root: Element, label: string) => [...root.querySelectorAll("label.check")].find((l) => l.textContent === label)!.querySelector("input")!;
  const first = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  await settled(() => box(first.root, "Regex").click());
  first.unmount();
  const again = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => again.unmount());
  assert.ok(box(again.root, "Regex").checked);
  assert.ok(!box(again.root, "Match case").checked);
});

test("Find in files says how many matches it found, in how many files", () => {
  assert.equal(matchCount([{ path: "a" }, { path: "a" }, { path: "b" }]), "3 matches in 2 files");
  assert.equal(matchCount([{ path: "a" }]), "1 match in 1 file");
});

test("a match in Replace in files opens its file at its line", async () => {
  const opened: string[] = [];
  const view = await mount(h(MatchText, { m: { line: 7, before: "a ", text: "old", with: "new", after: "" }, label: "src/x.ts", onOpen: () => opened.push("x") }));
  const b = view.root.querySelector("button")!;
  assert.equal(b.getAttribute("aria-label"), "Open src/x.ts at line 7");
  await settled(() => b.click());
  assert.deepEqual(opened, ["x"]);
  view.unmount();
});

test("a tab strip too long for its group scrolls with the wheel and lists every tab behind a button", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const proto = window.HTMLElement.prototype as unknown as object;
  const was = { sw: Object.getOwnPropertyDescriptor(proto, "scrollWidth"), cw: Object.getOwnPropertyDescriptor(proto, "clientWidth") };
  Object.defineProperty(proto, "scrollWidth", { configurable: true, get: () => 900 });
  Object.defineProperty(proto, "clientWidth", { configurable: true, get: () => 300 });
  t.after(() => {
    delete (proto as Record<string, unknown>).scrollWidth;
    delete (proto as Record<string, unknown>).clientWidth;
    if (was.sw) Object.defineProperty(proto, "scrollWidth", was.sw);
    if (was.cw) Object.defineProperty(proto, "clientWidth", was.cw);
  });
  const tabs: Tab[] = [
    { kind: "file", path: "a.ts", checkout: "" },
    { kind: "file", path: "b.ts", checkout: "" },
  ];
  const picked: Tab[] = [];
  const view = await mount(h(App.Provider, { value: app }, h(TabRow, { tabs, onSelect: (x: Tab) => void picked.push(x), children: h("span", {}, "tabs") })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".tabs-all"));
  const strip = view.root.querySelector<HTMLElement>(".tabs")!;
  await settled(() => strip.dispatchEvent(new window.WheelEvent("wheel", { deltaY: 60, bubbles: true, cancelable: true }) as unknown as Event));
  assert.equal(strip.scrollLeft, 60, "the wheel scrolls the strip sideways");
  await settled(() => view.root.querySelector<HTMLButtonElement>(".tabs-all")!.click());
  await settled(() => button(view.root, "b.ts").click());
  assert.deepEqual(picked, [tabs[1]]);
});

test("Ctrl and the wheel zoom a terminal within its limits, and Ctrl+Shift+C and V copy and paste off a Mac", () => {
  assert.equal(zoomAfter(0, 14, -100), 1, "up is bigger");
  assert.equal(zoomAfter(0, 14, 100), -1);
  assert.equal(zoomAfter(zoomMax - 14, 14, -100), zoomMax - 14, "no bigger than the largest");
  assert.equal(zoomAfter(zoomMin - 14, 14, 100), zoomMin - 14);
  assert.ok(zoomsBy({ ctrlKey: true, metaKey: false }, false));
  assert.ok(zoomsBy({ ctrlKey: false, metaKey: true }, true));
  assert.ok(!zoomsBy({ ctrlKey: false, metaKey: true }, false));
  const k = (code: string, shift = true) => ({ code, ctrlKey: true, shiftKey: shift, altKey: false, metaKey: false });
  assert.equal(clipboardKey(k("KeyC"), false), "copy");
  assert.equal(clipboardKey(k("KeyV"), false), "paste");
  assert.equal(clipboardKey(k("KeyC", false), false), undefined, "Ctrl+C is the program's");
  assert.equal(clipboardKey(k("KeyC"), true), undefined, "a Mac copies with Cmd");
});

test("a terminal zoomed in its window offers to reset its text size", () => {
  const term = { getSelection: () => "", paste: () => {}, selectAll: () => {}, clear: () => {}, focus: () => {} };
  const app = { readOnly: false, say: () => {} };
  let reset = 0;
  assert.ok(!terminalItems(app, { term, zoomed: () => false, resetZoom: () => reset++ }).some((i) => i.label === "Reset text size"));
  const item = terminalItems(app, { term, zoomed: () => true, resetZoom: () => reset++ }).find((i) => i.label === "Reset text size")!;
  item.run();
  assert.equal(reset, 1);
});

test("a terminal names its colours from the editor's: errors red, success green, links blue", () => {
  const tokens: Record<string, string> = { "--tty": "#0c0d0f", "--term": "#d6d6d2", "--bad": "#ff8a7c", "--ok": "#7fd1a3", "--y": "#ffd21f", "--bl": "#5b83ff", "--lk": "#9fb6ff", "--com": "#8e9198", "--tx": "#e9e9e6", "--sel": "#2f3d6b" };
  const theme = terminalTheme((n) => tokens[n]!, "--tty");
  assert.equal(theme.background, "#0c0d0f");
  assert.equal(theme.red, tokens["--bad"]);
  assert.equal(theme.green, tokens["--ok"]);
  assert.equal(theme.brightBlue, tokens["--lk"]);
  assert.equal(theme.brightBlack, tokens["--com"]);
});

test("a tab moves to the group beside it, which shows it, and its own group closes once empty", () => {
  const f = (path: string): Tab => ({ kind: "file", path, checkout: "" });
  const l: Layout = { groups: [{ tabs: [f("a"), f("b")], active: 0, pinned: [tabId(f("b"))] }, { tabs: [f("c")], active: 0 }], focused: 0, ratios: [1, 1] };
  const paths = (g: Layout["groups"][number]) => g.tabs.map((t) => (t as { path: string }).path);
  const moved = moveToGroup(l, tabId(f("b")), 1);
  // Pinned, so it stays pinned, first in its new group, and shown.
  assert.deepEqual(moved.groups.map(paths), [["a"], ["b", "c"]]);
  assert.deepEqual(moved.groups[1]!.pinned, [tabId(f("b"))]);
  assert.equal(moved.groups[1]!.active, 0);
  assert.equal(moved.focused, 1);
  const emptied = moveToGroup(l, tabId(f("c")), 0);
  assert.equal(emptied.groups.length, 1);
  assert.deepEqual(paths(emptied.groups[0]!), ["a", "b", "c"]);
  assert.equal(emptied.groups[0]!.active, 2);
  assert.equal(emptied.focused, 0);
});

test("Ctrl+\\ (Cmd+\\ on a Mac) splits the tab on screen to the right, or says why it cannot", async (t) => {
  const key = (mac: boolean) => ({ code: "Backslash", key: "\\", altKey: false, ctrlKey: !mac, metaKey: mac, shiftKey: false });
  assert.deepEqual(actionFor(key(false), "editor", false), { type: "splitRight" });
  assert.deepEqual(actionFor(key(true), "other", true), { type: "splitRight" });
  assert.equal(actionFor(key(false), "terminal", false), undefined, "a terminal keeps Ctrl+\\");
  assert.equal(comboLabel("Mod+Backslash", false), "Ctrl+\\");
  assert.equal(refused("splitRight", "Alt+Backslash", undefined, false), "A backslash goes with Ctrl alone.");

  const app = new Controller(createClient(new FakeHost().connect), memoryStorage());
  t.after(() => app.dispose());
  const f = (path: string): Tab => ({ kind: "file", path, checkout: "" });
  app.store.set({ width: "full" });
  app.setLayout({ groups: [{ tabs: [f("a")], active: 0 }], focused: 0, ratios: [1] });
  app.splitFocused();
  assert.equal(app.state.layout.groups.length, 1);
  assert.match(app.state.toast?.text ?? "", /needs another tab/);
  app.setLayout({ groups: [{ tabs: [f("a"), f("b")], active: 1 }], focused: 0, ratios: [1] });
  app.splitFocused();
  assert.deepEqual(app.state.layout.groups.map((g) => g.tabs.map((x) => (x as { path: string }).path)), [["a"], ["b"]]);
  app.setLayout({ groups: [{ tabs: [f("a"), f("c")], active: 0 }, { tabs: [f("b")], active: 0 }], focused: 0, ratios: [1, 1] });
  app.splitFocused();
  assert.equal(app.state.layout.groups.length, 2, "a full window holds two groups");
  assert.match(app.state.toast?.text ?? "", /no room/);
});
