// Long lists draw only the rows in sight: the file tree with a folder of
// 10,000 files and Changes with 10,000 changed files. happy-dom has no layout,
// so these tests give the scrollers a height and the rows a size.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { Windowed, drawnRows, indexOf, rowHeightOf, rowsInView, type WindowControl } from "../src/app/windowed.tsx";
import { useRef, useState } from "preact/hooks";
import { act } from "preact/test-utils";
import { FileTree } from "../src/files/Tree.tsx";
import { ChangesTool } from "../src/changes/Changes.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { fakeDesk } from "./fakedesk.ts";
import { mount, settled, until, window } from "./dom.ts";
import { measureAsync } from "./renders.ts";

after(() => window.happyDOM.close());

const rowHeight = 28;
const viewHeight = 560; // 20 rows

/**
 * A layout for happy-dom: each .tool-body is viewHeight tall and scrolls,
 * each drawn row is rowHeight tall, and what is in a scroller moves up as it
 * scrolls. Returns what takes it away.
 */
function layout(): () => void {
  const proto = window.HTMLElement.prototype as unknown as HTMLElement;
  const height = Object.getOwnPropertyDescriptor(window.Element.prototype, "clientHeight") ?? Object.getOwnPropertyDescriptor(proto, "clientHeight");
  const rect = proto.getBoundingClientRect;
  Object.defineProperty(proto, "clientHeight", {
    configurable: true,
    get(this: HTMLElement) {
      return this.classList.contains("tool-body") ? viewHeight : 0;
    },
  });
  proto.getBoundingClientRect = function (this: HTMLElement) {
    const box = this.closest<HTMLElement>(".tool-body");
    const top = this === box || !box ? 0 : -box.scrollTop;
    return { top, bottom: top, left: 0, right: 0, x: 0, y: top, width: 0, height: this.dataset.row ? rowHeight : 0, toJSON() {} } as DOMRect;
  };
  return () => {
    if (height) Object.defineProperty(proto, "clientHeight", height);
    else delete (proto as { clientHeight?: number }).clientHeight;
    proto.getBoundingClientRect = rect;
  };
}

async function scroll(box: HTMLElement, top: number) {
  box.scrollTop = top;
  await settled(() => box.dispatchEvent(new window.Event("scroll") as unknown as Event));
}

const key = (el: Element, k: string) => el.dispatchEvent(new window.KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true }) as unknown as Event);

test("a window draws the rows in view and some past each edge, and the focused row wherever it is", () => {
  const r = rowsInView(10000, 100 * rowHeight, viewHeight, rowHeight);
  assert.deepEqual(r, { from: 70, to: 150 });
  assert.deepEqual(drawnRows(10000, { from: 0, to: 3 }, undefined), [0, 1, 2]);
  assert.deepEqual(drawnRows(10000, { from: 70, to: 72 }, 5), [5, 70, 71]);
  assert.deepEqual(drawnRows(10000, { from: 70, to: 72 }, 9000), [70, 71, 9000]);
  assert.deepEqual(drawnRows(100, { from: 0, to: 200 }, 150), [...Array(100).keys()], "rows past the count are not drawn");
  const keys = ["a", "b", "c"];
  assert.equal(indexOf(3, (i) => keys[i]!, "c", 2), 2, "the kept row is looked for where it was");
  assert.equal(indexOf(3, (i) => keys[i]!, "c", 0), 2, "and found when it has moved");
  assert.equal(indexOf(3, (i) => keys[i]!, "d", 0), -1, "or not, when it has gone");
});

test("a folder of 10,000 files draws a screenful, follows the scroll, says each row's place, and the keys reach both ends", { timeout: 120000 }, async (t) => {
  t.after(layout());
  const files: Record<string, string> = {};
  for (let f = 0; f < 10000; f++) files[`big/f${String(f).padStart(5, "0")}.ts`] = "x\n";
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", files);
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id, checkout: "" });
  const view = await mount(h(App.Provider, { value: app }, h(FileTree, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector('[data-path="big"]'));
  const box = view.root.querySelector<HTMLElement>(".tool-body")!;
  const rows = () => [...view.root.querySelectorAll<HTMLElement>(".tree-row[data-path]")];
  const opening = await measureAsync("open a folder of 10,000 files", async () => {
    await settled(() => view.root.querySelector<HTMLElement>('[data-path="big"]')!.click());
    await until(() => !!view.root.querySelector('[data-path="big/f00000.ts"]'), 60000);
    await settled();
  });
  // Before, all 10,000 were drawn.
  assert.ok((opening.get("FileLine") ?? 0) <= 100, `${opening.get("FileLine")} rows drawn on opening`);
  assert.ok(rows().length <= 100, `${rows().length} rows in the page`);
  const first = view.root.querySelector<HTMLElement>('[data-path="big/f00000.ts"]')!;
  assert.equal(first.getAttribute("aria-setsize"), "10000");
  assert.equal(first.getAttribute("aria-posinset"), "1");

  await scroll(box, 5000 * rowHeight);
  const middle = view.root.querySelector<HTMLElement>('[data-path="big/f04999.ts"]');
  assert.ok(middle, "scrolled halfway, the rows there are drawn");
  assert.equal(middle.getAttribute("aria-posinset"), "5000");
  assert.ok(rows().length <= 100, `${rows().length} rows in the page after scrolling`);
  const spacers = [...box.querySelectorAll<HTMLElement>("[role=none][style]")].reduce((n, el) => n + parseFloat(el.style.height || "0"), 0);
  assert.equal(spacers + (rows().length - 1) * rowHeight, 10001 * rowHeight, "spacers keep the list its full height");

  // The focused row stays drawn when scrolled away, and the arrows go on from it.
  middle.focus();
  await scroll(box, 0);
  assert.ok(view.root.querySelector('[data-path="big/f04999.ts"]'), "the focused row is still there");
  await settled(() => key(middle, "ArrowDown"));
  await until(() => document.activeElement?.getAttribute("data-path") === "big/f05000.ts");
  await settled(() => key(document.activeElement!, "End"));
  await until(() => document.activeElement?.textContent?.includes("Scratches") === true);
  await settled(() => key(document.activeElement!, "ArrowUp"));
  await until(() => document.activeElement?.getAttribute("data-path") === "big/f09999.ts");
  assert.equal(document.activeElement!.getAttribute("aria-posinset"), "10000");
  await settled(() => key(document.activeElement!, "ArrowLeft"));
  await until(() => document.activeElement?.getAttribute("data-path") === "big");
  await settled(() => key(document.activeElement!, "Home"));
  assert.ok(document.activeElement === rows()[0], "Home goes to the project's row");
});

test("Changes with 10,000 changed files draws a screenful, each row with its place", { timeout: 120000 }, async (t) => {
  t.after(layout());
  const x = await fakeDesk();
  t.after(x.done);
  x.host.changes.set(x.p.id, Array.from({ length: 10000 }, (_, i) => ({ path: `src/f${i}.ts`, index: ".", worktree: "M", conflict: false })));
  await x.app.refreshStatus();
  let view: Awaited<ReturnType<typeof mount>> | undefined;
  const drawn = await measureAsync("show 10,000 changes", async () => {
    view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
    await settled();
  });
  t.after(() => view!.unmount());
  assert.ok((drawn.get("ChangeRow") ?? 0) <= 100, `${drawn.get("ChangeRow")} rows drawn`);
  const items = view!.root.querySelectorAll("[role=listitem]");
  assert.ok(items.length > 0 && items.length <= 100, `${items.length} rows in the page`);
  assert.equal(items[0]!.getAttribute("aria-setsize"), "10000");
  await scroll(view!.root.querySelector<HTMLElement>(".changes-list")!, 9990 * rowHeight);
  assert.ok(view!.root.querySelector('[aria-label="Show diff of src/f9999.ts"]'), "the end is drawn when scrolled to");
});

test("type-ahead in the file tree finds a file that is not drawn", { timeout: 120000 }, async (t) => {
  t.after(layout());
  const files: Record<string, string> = { "big/zeta.ts": "x\n" };
  for (let f = 0; f < 1000; f++) files[`big/f${String(f).padStart(4, "0")}.ts`] = "x\n";
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", files);
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id, checkout: "" });
  const view = await mount(h(App.Provider, { value: app }, h(FileTree, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector('[data-path="big"]'));
  await settled(() => view.root.querySelector<HTMLElement>('[data-path="big"]')!.click());
  await until(() => !!view.root.querySelector('[data-path="big/f0000.ts"]'), 60000);
  assert.equal(view.root.querySelector('[data-path="big/zeta.ts"]'), null, "the last file starts out of sight");
  const first = view.root.querySelector<HTMLElement>('[data-path="big/f0000.ts"]')!;
  first.focus();
  await settled(() => key(first, "z"));
  await until(() => document.activeElement?.getAttribute("data-path") === "big/zeta.ts");
});

/** Changes showing paths, focused on the first row. */
async function changesWith(t: { after(f: () => unknown): void }, paths: string[]) {
  t.after(layout());
  const x = await fakeDesk();
  t.after(x.done);
  const set = (paths: string[]) => x.host.changes.set(x.p.id, paths.map((path) => ({ path, index: ".", worktree: "M", conflict: false })));
  set(paths);
  await x.app.refreshStatus();
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  await settled();
  const button = (path: string) => view.root.querySelector<HTMLElement>(`[aria-label="Show diff of ${path}"]`);
  return { x, view, set, button, box: view.root.querySelector<HTMLElement>(".changes-list")! };
}

test("type-ahead in Changes finds a file that is not drawn", { timeout: 120000 }, async (t) => {
  const paths = Array.from({ length: 1000 }, (_, i) => `src/f${String(i).padStart(4, "0")}.ts`);
  const { button } = await changesWith(t, [...paths, "src/zeta.ts"]);
  assert.equal(button("src/zeta.ts"), null, "the last file starts out of sight");
  const first = button("src/f0000.ts")!;
  first.focus();
  await settled(() => key(first, "z"));
  await until(() => document.activeElement === button("src/zeta.ts"));
});

test("a row focused while the list is short stays focused when it grows long and is scrolled away from", { timeout: 120000 }, async (t) => {
  const paths = Array.from({ length: 290 }, (_, i) => `src/m${String(i).padStart(4, "0")}.ts`);
  const { x, set, button, box } = await changesWith(t, paths);
  const focused = button("src/m0005.ts")!;
  focused.focus();
  set([...paths, ...Array.from({ length: 20 }, (_, i) => `src/z${String(i).padStart(2, "0")}.ts`)]);
  await x.app.refreshStatus();
  await settled();
  await scroll(box, 280 * rowHeight);
  assert.ok(button("src/z19.ts"), "the rows in view are drawn");
  assert.ok(focused.isConnected, "the focused row is still drawn");
  assert.equal(document.activeElement, focused, "and still has the focus");
});

test("the focused row of a long list stays focused when rows are added above it", { timeout: 120000 }, async (t) => {
  const paths = Array.from({ length: 1000 }, (_, i) => `src/m${String(i).padStart(4, "0")}.ts`);
  const { x, set, button, box } = await changesWith(t, paths);
  await scroll(box, 500 * rowHeight);
  const focused = button("src/m0500.ts")!;
  focused.focus();
  await scroll(box, 0);
  set([...Array.from({ length: 50 }, (_, i) => `src/a${String(i).padStart(2, "0")}.ts`), ...paths]);
  await x.app.refreshStatus();
  await settled();
  assert.ok(button("src/a00.ts"), "the new rows are drawn");
  assert.ok(focused.isConnected, "the focused row is still drawn");
  assert.equal(document.activeElement, focused, "and still has the focus");
});

// A list of names in a scroller, with its window's control and a way to
// change the names from outside.
function Names(p: { names: string[]; control: { current: WindowControl | undefined }; set: { current?: (n: string[]) => void } }) {
  const [names, setNames] = useState(p.names);
  p.set.current = setNames;
  const box = useRef<HTMLDivElement>(null);
  return h(
    "div",
    { class: "tool-body", ref: box },
    h(Windowed, { count: names.length, scroller: box, control: p.control, keyOf: (i: number) => names[i]!, row: (i: number) => h("button", null, names[i]) }),
  );
}

test("a revealed row is the one asked for, though rows are added before it is drawn", { timeout: 20000 }, async (t) => {
  t.after(layout());
  const names = Array.from({ length: 1000 }, (_, i) => `n${i}`);
  const control: { current: WindowControl | undefined } = { current: undefined };
  const set: { current?: (n: string[]) => void } = {};
  const view = await mount(h(Names, { names, control, set }));
  t.after(() => view.unmount());
  await settled();
  let got: string | undefined;
  await act(() => {
    control.current!.reveal(900, (row) => (got = row.textContent ?? undefined));
    set.current!(["new 1", "new 2", "new 3", ...names]);
  });
  await settled();
  assert.equal(got, "n900");
});

test("a row's height is the most common of those drawn, not the first row's", () => {
  assert.equal(rowHeightOf([60, 28, 28, 28]), 28, "an error row first");
  assert.equal(rowHeightOf([28, 60]), 28, "the smaller of two as common");
  assert.equal(rowHeightOf([0, 28.2, 27.9]), 28);
  assert.equal(rowHeightOf([]), undefined);
});

// Overrides one of the prototype's properties until the test ends.
function override<K extends keyof HTMLElement>(t: { after(f: () => unknown): void }, name: K, value: PropertyDescriptor) {
  const proto = window.HTMLElement.prototype as unknown as HTMLElement;
  const was = Object.getOwnPropertyDescriptor(proto, name);
  Object.defineProperty(proto, name, { configurable: true, ...value });
  t.after(() => (was ? Object.defineProperty(proto, name, was) : delete (proto as Partial<HTMLElement>)[name]));
}

test("a first row taller than the rest does not size the list", { timeout: 20000 }, async (t) => {
  t.after(layout());
  const rect = (window.HTMLElement.prototype as unknown as HTMLElement).getBoundingClientRect;
  override(t, "getBoundingClientRect", {
    value(this: HTMLElement) {
      const r = rect.call(this);
      return this.dataset.row === "0" ? { ...r, height: 90 } : r;
    },
  });
  const names = Array.from({ length: 1000 }, (_, i) => `n${i}`);
  const view = await mount(h(Names, { names, control: { current: undefined }, set: {} }));
  t.after(() => view.unmount());
  await settled();
  const box = view.root.querySelector<HTMLElement>(".tool-body")!;
  const drawn = [...box.querySelectorAll<HTMLElement>("[data-row]")].map((r) => Number(r.dataset.row));
  const end = box.lastElementChild as HTMLElement;
  assert.equal(end.style.height, `${(1000 - Math.max(...drawn) - 1) * rowHeight}px`);
});

test("a list redraws when its scroller is resized with nothing else drawn again", { timeout: 20000 }, async (t) => {
  t.after(layout());
  let tall = viewHeight;
  override(t, "clientHeight", {
    get(this: HTMLElement) {
      return this.classList.contains("tool-body") ? tall : 0;
    },
  });
  const observers: (() => void)[] = [];
  const real = globalThis.ResizeObserver;
  globalThis.ResizeObserver = class {
    constructor(readonly f: () => void) {}
    observe() {
      observers.push(this.f);
    }
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
  t.after(() => (globalThis.ResizeObserver = real));
  const names = Array.from({ length: 1000 }, (_, i) => `n${i}`);
  const view = await mount(h(Names, { names, control: { current: undefined }, set: {} }));
  t.after(() => view.unmount());
  await settled();
  const drawn = (name: string) => [...view.root.querySelectorAll("button")].some((b) => b.textContent === name);
  assert.ok(!drawn("n120"), "far down is not drawn at first");
  tall = 4000;
  await settled(() => observers.forEach((f) => f()));
  assert.ok(drawn("n120"), "the rows the taller scroller shows are drawn");
});
