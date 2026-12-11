// How much the window redraws with large inputs: a 50k-file checkout, a
// 20k-line file with its structure open, 100k commits, 500 TODO items and
// 200 bookmarks. Counts are of component renders, which do not depend on the
// machine; the times printed are for reading, not asserted.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h, options } from "preact";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { Shell } from "../src/app/Shell.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { fileKey } from "../src/files/buffers.ts";
import { act } from "preact/test-utils";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

// Component renders, by component name, while counting is on.
let counting = false;
const renders = new Map<string, number>();
const before = options.diffed;
options.diffed = (vnode) => {
  if (counting && typeof vnode.type === "function") {
    const name = (vnode.type as { displayName?: string; name: string }).displayName ?? vnode.type.name;
    // A memo's wrapper is diffed even when it skips its component; the component is what counts.
    if (!name.startsWith("Memo(")) renders.set(name, (renders.get(name) ?? 0) + 1);
  }
  before?.(vnode);
};
/**
 * Runs step n times, each in a synchronous act so that the renders and
 * effects it causes happen inside the timing, then lets the page settle.
 * The time is of that work only, not of the waits between steps.
 */
async function measure(what: string, n: number, step: (i: number) => void): Promise<{ total: number; by: Map<string, number>; ms: number }> {
  renders.clear();
  counting = true;
  let ms = 0;
  for (let i = 0; i < n; i++) {
    const t = performance.now();
    act(() => step(i));
    ms += performance.now() - t;
  }
  counting = false;
  await settled();
  const by = new Map(renders);
  const total = [...by.values()].reduce((a, b) => a + b, 0);
  const top = [...by].sort((a, b) => b[1] - a[1]).slice(0, 6).map(([n, c]) => `${n} ${c}`).join(", ");
  console.log(`PERF ${what}: ${ms.toFixed(0)} ms of work, ${total} renders (${top})`);
  return { total, by, ms };
}

/** For steps that wait on the host: the time includes those waits. */
async function measureAsync(what: string, run: () => Promise<void>): Promise<void> {
  renders.clear();
  counting = true;
  const t = performance.now();
  await run();
  const ms = performance.now() - t;
  counting = false;
  const total = [...renders.values()].reduce((a, b) => a + b, 0);
  const top = [...renders].sort((a, b) => b[1] - a[1]).slice(0, 6).map(([n, c]) => `${n} ${c}`).join(", ");
  console.log(`PERF ${what}: ${ms.toFixed(0)} ms with waits, ${total} renders (${top})`);
}

const bigLines = 20000;
const symbolCount = 2000;

async function desk() {
  const host = new FakeHost();
  const files: Record<string, string> = {};
  for (let d = 0; d < 50; d++) for (let f = 0; f < 1000; f++) files[`d${d}/f${f}.ts`] = d === 0 && f < 500 ? `// TODO item ${f}\n` : "x\n";
  files["big.go"] = Array.from({ length: bigLines }, (_, i) => `line ${i}`).join("\n") + "\n";
  const p = host.addProject("orchard", "/o", files);
  const at = (line: number) => ({ start: { line, character: 0 }, end: { line, character: 4 } });
  host.symbols.set("big.go", Array.from({ length: symbolCount }, (_, i) => ({ name: `fn${i}`, kind: "function", range: at(i * 10), selection: at(i * 10) })));
  host.commits = Array.from({ length: 100000 }, (_, i) => ({ id: i.toString(16).padStart(40, "0"), parents: [], author: "Ada", email: "a@x", date: "2026-03-01T10:00:00Z", subject: `Change ${i}` }));
  const storage = memoryStorage();
  storage.setItem(`flockdeck.bookmarks.${p.id}`, JSON.stringify(Array.from({ length: 200 }, (_, i) => ({ checkout: "", path: "big.go", line: i * 50 + 1, col: 1 }))));
  const app = new Controller(createClient(host.connect), storage);
  await settled();
  return { host, p, app };
}

test("typing in a large file with Structure and TODO open redraws only what changed", { timeout: 600000 }, async (t) => {
  const { app } = await desk();
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  app.openFile("big.go");
  app.showTool("structure", false);
  app.showResults("todo");
  await until(() => view.root.querySelectorAll(".tree-row").length === symbolCount, 60000);
  await until(() => /500 items/.test(view.root.textContent ?? ""), 60000);
  const ref = app.fileRef({ path: "big.go", checkout: "" });
  await until(() => !!app.buffers.get(fileKey(ref)));

  const caret = await measure("50 caret moves", 50, (i) => app.store.set({ cursor: { line: (i + 1) * 10 + 1, col: 2 } }));
  const typing = await measure("50 keystrokes", 50, (i) => app.buffers.edit(fileKey(ref), `x${i}\n` + app.buffers.get(fileKey(ref))!.text));
  // A caret move redraws the two rows whose mark moves, not the whole structure; a keystroke none.
  // Each move lands on another symbol, so its mark moves: two rows, the one
  // left and the one reached; the first move leaves none.
  const marked = caret.by.get("SymbolLine") ?? 0;
  assert.ok(marked >= 50 && marked <= 2 * 50, `caret: ${marked} symbol rows drawn`);
  assert.ok((typing.by.get("SymbolLine") ?? 0) === 0, `typing: ${typing.by.get("SymbolLine")} symbol rows drawn`);
  assert.ok(!caret.by.has("TodoView"), "a caret move does not redraw the TODO view");
});

test("the git log pages through 100k commits", { timeout: 600000 }, async (t) => {
  const { app } = await desk();
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  app.open({ kind: "gitLog", checkout: "" });
  await until(() => !!view.root.querySelector(".diff-rows .change-path"), 60000);
  const more = () => [...view.root.querySelectorAll("button")].find((b) => b.textContent === "Load more") as HTMLButtonElement | undefined;
  await measureAsync("20 pages of the git log", async () => {
    for (let i = 0; i < 20; i++) {
      const n = view.root.querySelectorAll(".change-path").length;
      await settled(() => more()!.click());
      await until(() => view.root.querySelectorAll(".change-path").length > n, 60000);
    }
  });
  const caret = await measure("50 caret moves with 2100 commits listed", 50, (i) => app.store.set({ cursor: { line: i + 1, col: 1 } }));
  assert.ok(!caret.by.has("GitLogTab"), "a caret move does not redraw the git log");
});

test("the file tree with a folder of 1000 files open, and the search box over 50k names", { timeout: 600000 }, async (t) => {
  const { app } = await desk();
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  app.showTool("files", false);
  await until(() => !!view.root.querySelector('[data-path="d0"]'), 60000);
  await measureAsync("open five folders of 1000 files", async () => {
    for (let d = 0; d < 5; d++) {
      await settled(() => view.root.querySelector<HTMLElement>(`[data-path="d${d}"]`)!.click());
      await until(() => !!view.root.querySelector(`[data-path="d${d}/f999.ts"]`), 60000);
    }
  });
  const caret = await measure("50 caret moves with 5000 tree rows", 50, (i) => app.store.set({ cursor: { line: i + 1, col: 1 } }));
  assert.ok(!caret.by.has("FileLine") && !caret.by.has("FileTree"), "a caret move does not redraw the file tree");
  app.store.set({ command: { chip: "Files" } });
  await until(() => !!view.root.querySelector("input[role=combobox]"));
  const input = view.root.querySelector<HTMLInputElement>("input[role=combobox]")!;
  await until(() => app.state.command !== undefined);
  await measureAsync("type 6 letters in the search box over 50k names", async () => {
    for (const q of ["f", "f9", "f99", "f999", "f999.", "f999.t"]) {
      input.value = q;
      await settled(() => input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event));
    }
  });
});
