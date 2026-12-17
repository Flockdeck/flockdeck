// Search: Go to file, Find in files and Replace in files.
import { mount, settled, until, window } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { lineQuery, rank, sections, textSearch } from "../src/search/search.ts";
import type { SearchHit } from "../../proto/ts/proto.ts";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { CommandBox, matchCount } from "../src/search/CommandBox.tsx";
import { MatchText } from "../src/search/MatchText.tsx";

test("names matching the file name come first", () => {
  const got = rank("sub", ["sub/other.ts", "src/checkout/submit.ts", "src/s-u-b.ts", "no.ts"], (x) => x);
  assert.deepEqual(got, ["src/checkout/submit.ts", "sub/other.ts", "src/s-u-b.ts"]);
  assert.equal(lineQuery(":42"), 42);
  assert.equal(lineQuery("a:42"), undefined);
});

test("text search streams its hits", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "needle\n".repeat(3) });
  const t = createClient(host.connect);
  await new Promise<void>((r) => t.watchState((s) => s.status === "connected" && r()));
  const hits = await new Promise<SearchHit[]>((resolve) => {
    textSearch(t, { projectId: p.id, checkout: "", query: "needle", caseSensitive: false }, (h, state) => {
      if (state === "done") resolve(h);
    });
  });
  assert.equal(hits.length, 3);
  assert.equal(hits[0]!.line, 1);
  t.close();
});

test("the section with the best match comes first, and scattered letters go once a strong match is there", () => {
  // Seen in the real Claude test: "Sign in" put a session whose name only
  // had the letters in order above the Sign in to Claude action.
  const sessions = ["Reply with the single word pong and nothing else"];
  const actions = ["New session", "Sign in to Claude"];
  const got = sections("Sign in", [
    { items: sessions, text: (x: string) => x, rows: (l: string[]) => l.map((x) => `session: ${x}`) },
    { items: actions, text: (x: string) => x, rows: (l: string[]) => l.map((x) => `action: ${x}`) },
  ]);
  // Its letters merely in order are left out once the action names the query.
  assert.deepEqual(got, ["action: Sign in to Claude"]);
  // Equal matches keep the given order.
  const tie = sections("a", [
    { items: ["a1"], text: (x: string) => x, rows: (l: string[]) => l },
    { items: ["a2"], text: (x: string) => x, rows: (l: string[]) => l },
  ]);
  assert.deepEqual(tie, ["a1", "a2"]);
});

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
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await settled(() => app.switchProject(p.id));
  app.desk.nav.visited({ checkout: "", path: "b/util.ts" });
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
  const app = deskController(createClient(host.connect), memoryStorage());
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

test("names in words rank the query at a word's start, then whole words before parts, then inside a word, then first letters", () => {
  const top = (query: string, items: string[]) => sections(query, [{ items, text: (x: string) => x, rows: (l: string[]) => l, prose: true }]);
  assert.deepEqual(top("term", ["Determine the cause", "Show terminal"]), ["Show terminal", "Determine the cause"], "a word's start before inside a word");
  assert.deepEqual(top("test", ["Run tests", "Run every test in the project"]), ["Run every test in the project", "Run tests"], "a whole word before part of one");
  assert.deepEqual(top("erge", ["Merge branch"]), ["Merge branch"], "inside a word still names it");
  assert.deepEqual(top("gts", ["Go to symbol", "Toggle split"]), ["Go to symbol"], "first letters of words in turn");
  assert.deepEqual(top("merge", ["Move Run configurations to Float"]), [], "letters scattered inside words do not");
});
