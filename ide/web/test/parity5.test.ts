// JetBrains parity, round 5: closing and pinning tabs, unsplitting, Select
// in Files, Copy reference, completion documentation and TODO filters.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { emptyLayout, isPinned, openTab, parseLayout, pinTab, splitRight, tabId, tabsToClose, unsplit, unsplitAll, type Layout, type Tab } from "../src/app/layout.ts";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { tabMenu } from "../src/app/TabStrip.tsx";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { actionFor, type Key } from "../src/app/shortcuts.ts";
import { DockArea, PaneLayer } from "../src/dock/Panes.tsx";
import { reference } from "../src/files/ops.ts";
import { CommandBox } from "../src/search/CommandBox.tsx";
import { clipboard, mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const file = (path: string): Tab => ({ kind: "file", path, checkout: "" });
const ids = (l: Layout, g = 0) => l.groups[g]!.tabs.map((t) => (t.kind === "file" ? t.path : t.kind));

async function desk(t: { after(f: () => unknown): void }, files: Record<string, string> = { "a.ts": "a\n", "b.ts": "b\n", "c.ts": "c\n" }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", files);
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  await settled(() => app.switchProject(p.id));
  return { host, p, app };
}

test("a pinned tab moves first, new tabs open after the pinned ones, and the pin is kept across a reload", () => {
  let l = ["a", "b", "c"].reduce((x, p) => openTab(x, file(p)), emptyLayout());
  l = pinTab(l, tabId(file("c")), true);
  assert.deepEqual(ids(l), ["c", "a", "b"]);
  assert.ok(isPinned(l, tabId(file("c"))));
  l = openTab({ ...l, groups: [{ ...l.groups[0]!, active: 0 }] }, file("d"));
  assert.deepEqual(ids(l), ["c", "d", "a", "b"], "beside the pinned tab, not before it");
  assert.deepEqual(parseLayout(JSON.stringify(l)).groups[0]!.pinned, [tabId(file("c"))]);
  l = pinTab(l, tabId(file("c")), false);
  assert.ok(!isPinned(l, tabId(file("c"))));
  assert.equal(l.groups[0]!.pinned, undefined);
});

test("Close others, all, to the right and unmodified keep the pinned tabs", () => {
  let l = ["a", "b", "c", "d"].reduce((x, p) => openTab(x, file(p)), emptyLayout());
  l = pinTab(l, tabId(file("a")), true);
  const strip = l.groups[0]!.tabs;
  const at = tabId(file("b"));
  const unsaved = (t: Tab) => t.kind === "file" && t.path === "d";
  const names = (xs: string[]) => xs.map((x) => x.split(":").at(-1));
  assert.deepEqual(names(tabsToClose(l, strip, at, "others", unsaved)), ["c", "d"]);
  assert.deepEqual(names(tabsToClose(l, strip, at, "all", unsaved)), ["b", "c", "d"]);
  assert.deepEqual(names(tabsToClose(l, strip, at, "right", unsaved)), ["c", "d"]);
  assert.deepEqual(names(tabsToClose(l, strip, at, "unmodified", unsaved)), ["b", "c"]);
});

test("Unsplit puts a group's tabs into the one beside it, and Unsplit all makes one group", () => {
  let l = ["a", "b", "c"].reduce((x, p) => openTab(x, file(p)), emptyLayout());
  l = splitRight(l, tabId(file("c")));
  l = splitRight(l, tabId(file("b")));
  assert.equal(l.groups.length, 3);
  const one = unsplit(l, 2);
  assert.equal(one.groups.length, 2);
  assert.deepEqual(ids(one, 1), ["b", "c"], "the last group goes into the one to its left, after its tabs");
  const first = unsplit(l, 0);
  assert.deepEqual(ids(first, 0), ["a", "b"], "the first group goes into the one to its right, before its tabs");
  const all = unsplitAll(l);
  assert.equal(all.groups.length, 1);
  assert.deepEqual(ids(all).sort(), ["a", "b", "c"]);
});

test("the tab menu closes many tabs with one question for unsaved ones, pins, and unsplits", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  for (const p of ["a.ts", "b.ts", "c.ts"]) await settled(() => app.openFile(p));
  const strip = () => app.state.layout.groups[0]!.tabs;
  const item = (tab: Tab, label: string) => tabMenu(app, tab, strip()).find((i) => i.label === label)!;
  item(file("a.ts"), "Pin tab").run();
  assert.ok(isPinned(app.state.layout, tabId(file("a.ts"))));
  assert.ok(item(file("a.ts"), "Unpin tab"));
  item(file("b.ts"), "Close all").run();
  await settled();
  assert.deepEqual(ids(app.state.layout).sort(), ["a.ts"], "the pinned tab stays");
  assert.equal(app.state.dialog, undefined);
  await settled(() => app.openFile("b.ts"));
  app.split(tabId(file("b.ts")));
  assert.equal(app.state.layout.groups.length, 2);
  item(file("b.ts"), "Unsplit").run();
  assert.equal(app.state.layout.groups.length, 1);
});

const key = (code: string, k: Partial<Key> = {}): Key => ({ code, key: code, altKey: false, ctrlKey: false, metaKey: false, shiftKey: false, ...k });

test("Select in Files opens the file's folders in Files and selects its row; Alt+F1 asks for it", { timeout: 20000 }, async (t) => {
  assert.deepEqual(actionFor(key("F1", { key: "F1", altKey: true }), "editor", false), { type: "selectInFiles" });
  assert.deepEqual(actionFor(key("F1", { key: "F1", altKey: true, metaKey: true }), "editor", true), { type: "selectInFiles" });
  const { app } = await desk(t, { "a.ts": "a\n", "src/deep/b.ts": "b\n" });
  app.hidePane("files");
  const view = await mount(h(App.Provider, { value: app }, [h(DockArea, { area: "left" }), h(PaneLayer, {})]));
  t.after(() => view.unmount());
  await settled(() => app.openFile("src/deep/b.ts"));
  await settled(() => app.selectInFiles(file("src/deep/b.ts") as { path: string; checkout: string }));
  assert.ok(app.paneShown("files"));
  await until(() => (document.activeElement as HTMLElement | null)?.dataset?.path === "src/deep/b.ts");
  const rows = [...view.root.querySelectorAll<HTMLElement>(".tree-row[data-path]")].map((r) => r.dataset.path);
  assert.deepEqual(rows, ["", "src", "src/deep", "src/deep/b.ts", "a.ts"], "the project, then the folders opened down to the file");
});

test("Copy reference copies path:line, or the lines selected, and Copy path the path", { timeout: 20000 }, async (t) => {
  assert.equal(reference("src/a.ts", 12), "src/a.ts:12");
  assert.equal(reference("src/a.ts", 3, 5), "src/a.ts:3-5");
  const written = clipboard(t, async () => "");
  const { app } = await desk(t);
  await settled(() => app.openFile("b.ts"));
  app.store.set({ cursor: { line: 1, col: 1 }, command: { chip: "Actions" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  const input = view.root.querySelector<HTMLInputElement>("input[role=combobox]")!;
  await settled(() => {
    input.value = "copy reference";
    input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  const row = [...view.root.querySelectorAll<HTMLButtonElement>(".command-row")].find((r) => r.textContent?.includes("Copy reference"))!;
  await settled(() => row.click());
  await until(() => written.length > 0);
  assert.deepEqual(written, ["b.ts:1"]);
  const copyPath = tabMenu(app, file("b.ts"), app.state.layout.groups[0]!.tabs).find((i) => i.label === "Copy path")!;
  await settled(() => copyPath.run());
  await until(() => written.length > 1);
  assert.equal(written[1], "b.ts");
});
