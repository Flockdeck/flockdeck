// How much a review of many files redraws: the host lists up to 1000 files,
// and each line of each is a row with its number and its comments.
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
import { isMac } from "../src/app/ctx.ts";
import { Announcer } from "../src/app/announce.tsx";
import { drawnFirst, drawsLater, laterFrom, stepChange } from "../src/review/later.ts";
import { mount, settled, until } from "./dom.ts";
import { measure, measureAsync } from "./renders.ts";

const files = 1000;
const linesEach = 6;

test("a 1000-file review: marking one viewed or starting a comment redraws that file, and an unrelated change redraws no line", { timeout: 120000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  let diff = "";
  for (let i = 0; i < files; i++) {
    diff += `diff --git a/f${i}.ts b/f${i}.ts\nindex aaa${i}..bbb${i} 100644\n@@ -1,3 +1,3 @@\n`;
    for (let j = 0; j < linesEach / 2; j++) diff += `-old ${i} ${j}\n+new ${i} ${j}\n`;
  }
  host.merge = { ...host.merge, diff };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(BranchDiff, { checkout: "/work/orchard-wt/side" })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll("section").length === files, 60000);
  await settled();
  const lines = files * linesEach;
  assert.ok(view.root.querySelectorAll(".branch-line").length < lines, "only the first files' lines are drawn");

  const boxes = [...view.root.querySelectorAll<HTMLInputElement>(".diff-file-head input")];
  const marked = await measure("marking 1 of 1000 files viewed", 1, () => boxes[500]!.click());
  assert.ok((marked.by.get("ReviewFileView") ?? 0) <= 2, `files redrawn: ${marked.by.get("ReviewFileView")}`);
  assert.ok((marked.by.get("LineComments") ?? 0) < linesEach * 2, `line comments redrawn: ${marked.by.get("LineComments")}`);

  const number = view.root.querySelector<HTMLButtonElement>("section:nth-of-type(3) .diff-num.is-commentable")!;
  const started = await measure("starting a comment in a 1000-file review", 1, () => number.click());
  assert.ok((started.by.get("LineNumber") ?? 0) < lines / 10, `line numbers redrawn: ${started.by.get("LineNumber")}`);

  const other = await measure("an unrelated change to the app's state", 1, () => app.store.set({ cursor: { line: 2, col: 1 } }));
  assert.equal(other.by.get("LineComments") ?? 0, 0, "no line redraws for a change it does not show");
});

test("a review of 1000 files of 20 lines each opens drawing the lines in sight, not all 20,000", { timeout: 120000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  let diff = "";
  for (let i = 0; i < files; i++) {
    diff += `diff --git a/f${i}.ts b/f${i}.ts\nindex aaa${i}..bbb${i} 100644\n@@ -1,10 +1,10 @@\n`;
    for (let j = 0; j < 10; j++) diff += `-old ${i} ${j}\n+new ${i} ${j}\n`;
  }
  host.merge = { ...host.merge, diff };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  let view: Awaited<ReturnType<typeof mount>> | undefined;
  const opened = await measureAsync("opening a review of 1000 files, 20,000 lines", async () => {
    view = await mount(h(App.Provider, { value: app }, h(BranchDiff, { checkout: "/work/orchard-wt/side" })));
    await until(() => view!.root.querySelectorAll("section").length === files, 60000);
    await settled();
  });
  t.after(() => view!.unmount());
  const drawn = view!.root.querySelectorAll(".branch-line").length;
  console.log(`PERF lines drawn at open: ${drawn}, LineNumber renders ${opened.get("LineNumber") ?? 0}`);
  assert.equal(view!.root.querySelectorAll(".diff-file-head").length, files, "every file's name is there, to read and move between");
  assert.ok(drawn < 2000, `${drawn} lines drawn at open`);
});

test("in a long review, the keys reach a change in a file not drawn yet, a file coming near is drawn, and Ctrl+F draws all for the page's find", { timeout: 120000 }, async (t) => {
  // The scroller's observer, as the browser runs it: told by the test what comes near.
  const watched: Element[] = [];
  let told: ((entries: { target: Element; isIntersecting: boolean }[]) => void) | undefined;
  const real = globalThis.IntersectionObserver;
  globalThis.IntersectionObserver = class {
    constructor(cb: (entries: { target: Element; isIntersecting: boolean }[]) => void) {
      told = cb;
    }
    observe(el: Element) {
      watched.push(el);
    }
    disconnect() {}
    unobserve() {}
  } as unknown as typeof IntersectionObserver;
  t.after(() => void (globalThis.IntersectionObserver = real));
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  let diff = "";
  for (let i = 0; i < 200; i++) {
    diff += `diff --git a/f${i}.ts b/f${i}.ts\nindex aaa${i}..bbb${i} 100644\n@@ -1,5 +1,5 @@\n`;
    for (let j = 0; j < 5; j++) diff += `-old ${i} ${j}\n+new ${i} ${j}\n`;
  }
  host.merge = { ...host.merge, diff };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(BranchDiff, { checkout: "/work/orchard-wt/side" })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll("section").length === 200, 60000);
  await settled();
  const drawnFiles = () => new Set([...view.root.querySelectorAll(".branch-line")].map((l) => l.closest("section")!.getAttribute("data-file"))).size;
  const first = drawnFiles();
  assert.ok(first > 0 && first < 200, `${first} files drawn at open`);
  // The next change after the last drawn file's lines is in a file not drawn: it is drawn and focused.
  const last = [...view.root.querySelectorAll<HTMLElement>(".branch-line")].at(-1)!;
  last.querySelector<HTMLElement>("button")!.focus();
  await settled(() => last.dispatchEvent(new KeyboardEvent("keydown", { key: "F7", ctrlKey: !isMac(), metaKey: isMac(), bubbles: true })));
  await until(() => document.activeElement?.closest("section")?.getAttribute("data-file") === String(first));
  assert.equal(drawnFiles(), first + 1);
  // A file the scroller comes near is drawn.
  const later = watched.find((el) => el.isConnected && el.getAttribute("data-later") === "150")!;
  assert.ok(later, "a file far down waits to be drawn");
  await settled(() => told!([{ target: later, isIntersecting: true }]));
  assert.ok(view.root.querySelector('section[data-file="150"] .branch-line'), "drawn once near");
  // The page's find reads the whole review.
  await settled(() => document.dispatchEvent(new KeyboardEvent("keydown", { key: "f", ctrlKey: true, bubbles: true })));
  assert.equal(drawnFiles(), 200);
});

test("a long review's changes are stepped through as the drawn ones were, and its first files fill a screen", () => {
  const changes = [{ file: 0, line: 0 }, { file: 0, line: 5 }, { file: 2, line: 0 }];
  assert.equal(stepChange(changes, { file: -1, line: -1 }, 1), 0, "from nothing, the first");
  assert.equal(stepChange(changes, { file: 0, line: 0 }, 1), 1);
  assert.equal(stepChange(changes, { file: 0, line: 3 }, -1), 0, "inside a change, back to its start");
  assert.equal(stepChange(changes, { file: 0, line: 0 }, -1), -1, "before the first, none");
  assert.equal(stepChange(changes, { file: 2, line: -1 }, 1), 2, "from a file's name, its first change");
  assert.equal(stepChange(changes, { file: 2, line: 0 }, 1), -1);
  assert.equal(drawnFirst([100, 100, 100, 100]), 3);
  assert.equal(drawnFirst([5000]), 1);
  assert.ok(!drawsLater([laterFrom]) && drawsLater([laterFrom, 1]));
});

test("Alt+Shift+Down steps through a long review's comments, drawing a file not drawn yet, and says which of how many", { timeout: 120000 }, async (t) => {
  const real = globalThis.IntersectionObserver;
  globalThis.IntersectionObserver = class {
    observe() {}
    disconnect() {}
    unobserve() {}
  } as unknown as typeof IntersectionObserver;
  t.after(() => void (globalThis.IntersectionObserver = real));
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  let diff = "";
  for (let i = 0; i < 200; i++) {
    diff += `diff --git a/f${i}.ts b/f${i}.ts\nindex aaa${i}..bbb${i} 100644\n@@ -1,5 +1,5 @@\n`;
    for (let j = 0; j < 5; j++) diff += `-old ${i} ${j}\n+new ${i} ${j}\n`;
  }
  host.merge = { ...host.merge, diff };
  const checkout = "/work/orchard-wt/side";
  host.comments.push(
    { id: "near", path: "f0.ts", side: "new", line: 1, endLine: 1, lines: ["new 0 0"], body: "First.", checkout },
    { id: "far", path: "f150.ts", side: "new", line: 2, endLine: 2, lines: ["new 150 1"], body: "Far down.", checkout },
  );
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, [h(BranchDiff, { checkout }), h(Announcer, {})]));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector('[data-comment="near"]'), 60000);
  assert.equal(view.root.querySelector('[data-comment="far"]'), null, "its file is not drawn yet");
  assert.match(view.root.querySelector(".comments-bar")!.textContent!, /2 comments/);
  const rows = view.root.querySelector<HTMLElement>(".diff-rows")!;
  const press = () => rows.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", altKey: true, shiftKey: true, bubbles: true }));
  rows.focus();
  await settled(press);
  assert.equal((document.activeElement as HTMLElement).dataset.comment, "near");
  await settled(press);
  await until(() => (document.activeElement as HTMLElement | null)?.dataset.comment === "far");
  assert.match(view.root.querySelector(".comments-bar")!.textContent!, /Comment 2 of 2/);
  await until(() => /Comment 2 of 2, on f150\.ts:2\./.test(view.root.textContent!));
  await settled(press);
  await until(() => /This is the last comment\./.test(view.root.textContent!));
});
