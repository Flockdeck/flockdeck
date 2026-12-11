// One Tab stop for a list, and the tool windows' shortcuts.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { DockArea, PaneLayer } from "../src/dock/Panes.tsx";
import { toolShortcut, worktreesShortcut } from "../src/app/dockfocus.ts";
import { Trees } from "../src/trees/Trees.tsx";
import { placeTabStop, typeAheadTarget } from "../src/app/roving.ts";
import { fakeDesk } from "./fakedesk.ts";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

function list(...rows: { name: string; key: string; disabled?: boolean; current?: boolean }[]) {
  const box = document.createElement("div");
  for (const r of rows) {
    const b = document.createElement("button");
    b.className = "item";
    b.dataset.key = r.key;
    b.disabled = !!r.disabled;
    if (r.current) b.setAttribute("aria-current", "true");
    b.innerHTML = `<span class="list-title">${r.name}</span>`;
    box.append(b);
  }
  document.body.append(box);
  return { box, items: [...box.querySelectorAll<HTMLButtonElement>(".item")] };
}

test("the Tab stop is the item used last, else the current one, else the first that can take the focus", (t) => {
  const { box, items } = list({ name: "Gone", key: "g", disabled: true }, { name: "Alpha", key: "a" }, { name: "Beta", key: "b", current: true });
  t.after(() => box.remove());
  const stop = (last?: string) => placeTabStop(box, ".item", last)?.dataset.key;
  assert.equal(stop("a"), "a");
  assert.equal(stop("missing"), "b");
  items[2]!.removeAttribute("aria-current");
  assert.equal(stop(), "a", "a disabled item is never the stop");
  assert.deepEqual(items.map((i) => i.tabIndex), [-1, 0, -1]);
});

test("type-ahead goes to the next name with the letters typed, round to the top", (t) => {
  const { box, items } = list({ name: "Bravo", key: "1" }, { name: "beta", key: "2" }, { name: "Alpha", key: "3" });
  t.after(() => box.remove());
  assert.ok(typeAheadTarget(items, items[0], "b") === items[1], "one letter looks past the item");
  assert.ok(typeAheadTarget(items, items[1], "b") === items[0], "and goes round");
  assert.ok(typeAheadTarget(items, items[0], "br") === items[0], "more letters may stay");
  assert.equal(typeAheadTarget(items, items[0], "z"), undefined);
});

test("a tool window's shortcut moves the focus in, and again from inside hides it and gives the focus back", { timeout: 20000 }, async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  const view = await mount(h(App.Provider, { value: x.app }, [h(DockArea, { area: "left" }), h(PaneLayer, {})]));
  t.after(() => view.unmount());
  const before = document.createElement("button");
  document.body.append(before);
  t.after(() => before.remove());
  before.focus();

  await settled(() => toolShortcut(x.app, "files"));
  assert.equal(x.app.paneShown("files"), true);
  await until(() => !!document.activeElement?.closest("aside.tool"));
  assert.ok(document.activeElement?.classList.contains("tree-row"), "the tree's Tab stop has the focus");

  await settled(() => toolShortcut(x.app, "files"));
  assert.equal(x.app.paneShown("files"), false);
  await until(() => document.activeElement === before);

  // Shown already, with the focus elsewhere: the shortcut moves the focus in and leaves it shown.
  await settled(() => toolShortcut(x.app, "files"));
  await until(() => !!document.activeElement?.closest("aside.tool"));
  before.focus();
  await settled(() => toolShortcut(x.app, "files"));
  assert.equal(x.app.paneShown("files"), true);
  await until(() => !!document.activeElement?.closest("aside.tool"));
});

test("Worktrees' shortcut moves the focus into its tab, and again from there gives it back and leaves the tab open", { timeout: 20000 }, async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  const view = await mount(h(App.Provider, { value: x.app }, h(Trees, {})));
  t.after(() => view.unmount());
  const before = document.createElement("button");
  document.body.append(before);
  t.after(() => before.remove());
  before.focus();
  await settled(() => worktreesShortcut(x.app));
  assert.equal(x.app.activeTab()?.kind, "trees");
  await until(() => !!document.activeElement?.closest(".worktrees"));
  await settled(() => worktreesShortcut(x.app));
  assert.ok(document.activeElement === before);
  assert.equal(x.app.activeTab()?.kind, "trees");
});
