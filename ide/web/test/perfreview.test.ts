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
import { mount, settled, until } from "./dom.ts";
import { measure } from "./renders.ts";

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
  assert.equal(view.root.querySelectorAll(".branch-line").length, lines);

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
