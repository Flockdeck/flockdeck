// Large diffs on the desk and the phone: a change of 20,000 lines across 300
// files, as the host sends it (each patch at most 256 KB, files past that
// listed without their lines), and one file of thousands of lines. Counts
// are of lines and elements drawn, and component renders.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { BranchDiff } from "../src/review/Review.tsx";
import type { ReviewFile } from "../../proto/ts/proto.ts";
import { button, mount, settled, until } from "./dom.ts";
import { measure, measureAsync } from "./renders.ts";

const cap = 256 << 10;
const line = (i: number, j: number) => `  const value${j} = compute(${i}, ${j}, "a line of a change");`;

/** A patch of files files of each lines, cut at the host's cap as the host cuts it. */
function patch(files: number, each: number, name = (i: number) => `src/f${i}.ts`) {
  let text = "";
  const list: ReviewFile[] = [];
  for (let i = 0; i < files; i++) {
    let chunk = `diff --git a/${name(i)} b/${name(i)}\nindex aaa..bbb 100644\n@@ -1,${each / 2} +1,${each / 2} @@\n`;
    for (let j = 0; j < each / 2; j++) chunk += `-${line(i, j)}\n+${line(i, j)} // changed\n`;
    const cut = text.length + chunk.length > cap;
    if (!cut) text += chunk;
    list.push({ path: name(i), rel: name(i), added: each / 2, removed: each / 2, ...(cut && { cut: true }) });
  }
  return { text, list };
}

function observer(t: { after(f: () => unknown): void }) {
  const watched: Element[] = [];
  let told: ((entries: { target: Element; isIntersecting: boolean }[]) => void) | undefined;
  const real = globalThis.IntersectionObserver;
  globalThis.IntersectionObserver = class {
    constructor(cb: typeof told) {
      told = cb;
    }
    observe(el: Element) {
      watched.push(el);
    }
    disconnect() {}
    unobserve() {}
  } as unknown as typeof IntersectionObserver;
  t.after(() => void (globalThis.IntersectionObserver = real));
  // Scrolling to the end: every file waiting comes near, in turn.
  const scrollAll = async () => {
    for (const el of watched) if (el.isConnected) await settled(() => told!([{ target: el, isIntersecting: true }]));
  };
  return { scrollAll, watched };
}

async function desk(t: { after(f: () => unknown): void }, merge: object) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.merge = { ...host.merge, ...merge };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  let view: Awaited<ReturnType<typeof mount>> | undefined;
  await measureAsync("opening the diff", async () => {
    view = await mount(h(App.Provider, { value: app }, h(BranchDiff, { checkout: "/work/orchard-wt/side" })));
    await until(() => view!.root.querySelectorAll("section").length > 0, 60000);
    await settled();
  });
  t.after(() => view!.unmount());
  return { host, app, view: view! };
}

const count = (root: Element, what: string) => {
  const lines = root.querySelectorAll(".branch-line").length;
  const nodes = root.querySelectorAll("*").length;
  console.log(`PERF ${what}: ${lines} lines drawn, ${nodes} elements`);
  return lines;
};

test("a 20,000-line branch diff of 300 files opens drawing the lines in sight, and draws the rest as they come near", { timeout: 300000 }, async (t) => {
  const { scrollAll, watched } = observer(t);
  const { text, list } = patch(300, 66);
  const { view } = await desk(t, { diff: text, diffFiles: list, diffCut: false });
  const sent = list.filter((f) => !f.cut).length * 66;
  assert.ok(count(view.root, "a 300-file branch diff at open") < 600);
  // Each file waiting is watched from the start, not from the next redraw.
  assert.equal(watched.length, view.root.querySelectorAll("[data-later]").length);
  await scrollAll();
  assert.equal(count(view.root, "a 300-file branch diff scrolled to the end"), sent);
  const boxes = [...view.root.querySelectorAll<HTMLInputElement>(".diff-file-head input")];
  const marked = await measure("marking one of 300 files viewed", 1, () => boxes[50]!.click());
  assert.ok((marked.by.get("ReviewFileView") ?? 0) <= 2);
});

test("work not committed yet opens drawing the lines in sight, as the branch's do", { timeout: 300000 }, async (t) => {
  observer(t);
  const { text, list } = patch(300, 66);
  const { view } = await desk(t, { uncommitted: text, uncommittedFiles: list });
  assert.ok(count(view.root, "300 uncommitted files at open") < 600);
});

test("a file of 4,000 lines is folded with its size until its lines are asked for", { timeout: 300000 }, async (t) => {
  observer(t);
  const { text, list } = patch(1, 4000, () => "src/schema.ts");
  assert.ok(!list[0]!.cut, "it fits in what the host sends");
  const { view } = await desk(t, { diff: text, diffFiles: list });
  assert.equal(count(view.root, "a 4,000-line file at open"), 0);
  assert.match(view.root.textContent!, /A large file: 4,000 lines\./);
  await settled(() => button(view.root, "Show its lines").click());
  assert.equal(count(view.root, "a 4,000-line file shown"), 4000);
});

test("on the phone a large file is folded with its size, and opening a file redraws its row, not the other 299", { timeout: 300000 }, async (t) => {
  const { Review } = await import("../src/phone/review/Review.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "x\n" });
  const paths = Array.from({ length: 298 }, (_, i) => `src/f${i}.ts`);
  paths.push("src/schema.ts", "package-lock.json");
  host.changes.set(p.id, paths.map((path) => ({ path, index: " ", worktree: "M", conflict: false })));
  const hunk = (n: number, text: (j: number) => string) => {
    let d = `@@ -1,${n / 2} +1,${n / 2} @@\n`;
    for (let j = 0; j < n / 2; j++) d += `-${text(j)}\n+${text(j)}x\n`;
    return d;
  };
  for (let i = 0; i < 298; i++) host.diffs.set(`src/f${i}.ts`, hunk(66, (j) => line(i, j)));
  // The host sends at most 256 KB of a file's diff, to its last whole line.
  const capped = (d: string) => (d.length > cap ? d.slice(0, d.lastIndexOf("\n", cap) + 1) : d);
  host.diffs.set("src/schema.ts", capped(hunk(4000, (j) => line(0, j))));
  host.diffs.set("package-lock.json", capped(hunk(12000, (j) => `"node_modules/p${j}": "1.0.${j}",`)));
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await settled();
  let view: Awaited<ReturnType<typeof mount>> | undefined;
  await measureAsync("phone: opening Review with 300 changes", async () => {
    view = await mount(h(App.Provider, { value: app }, h(Review, { onOpen: () => {} })));
    await until(() => view!.root.querySelectorAll("[aria-expanded]").length >= 300, 60000);
    await settled();
  });
  t.after(() => view!.unmount());
  const row = (name: string) => [...view!.root.querySelectorAll<HTMLButtonElement>("[aria-expanded]")].find((b) => b.textContent!.includes(name))!;
  const open = (name: string) =>
    measureAsync(`phone: opening ${name}`, async () => {
      await settled(() => row(name).click());
      await until(() => view!.root.querySelectorAll(".phone-diff div, .review-cut").length > 0, 60000);
      await settled();
    });
  const diffLines = () => view!.root.querySelectorAll(".phone-diff div").length;
  await open("schema.ts");
  assert.equal(diffLines(), 0);
  assert.match(view!.root.textContent!, /A large file: 4,001 lines\./);
  await settled(() => button(view!.root, "Show its lines").click());
  assert.equal(diffLines(), 4001, "its lines and its hunk's heading");
  await settled(() => row("schema.ts").click());
  const lock = await open("package-lock.json");
  assert.equal(diffLines(), 0);
  assert.ok((lock.get("ChangeHead") ?? 0) <= 2, `${lock.get("ChangeHead")} rows redrawn`);
});
