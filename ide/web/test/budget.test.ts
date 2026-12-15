import { test } from "node:test";
import assert from "node:assert/strict";
import { checkBudgets, firstLoad, type Chunk } from "../src/bundle/budget.ts";
import { readWebFile } from "./webfiles.ts";

const chunks: Chunk[] = [
  { file: "assets/index-AbC12_-z.js", imports: [], packed: 600 },
  { file: "assets/Shell-B-2HnROo.js", imports: ["assets/index-AbC12_-z.js", "assets/Panes-0000aaaa.js"], packed: 300 },
  { file: "assets/Panes-0000aaaa.js", imports: ["assets/index-AbC12_-z.js"], packed: 100 },
  // Loaded only when it opens, so not imported up front by anything.
  { file: "assets/Settings-1111bbbb.js", imports: ["assets/index-AbC12_-z.js"], packed: 5000 },
];

test("a first load is the chunk and what it imports up front, each once, and nothing loaded later", () => {
  const load = firstLoad(chunks, "Shell")!.map((c) => c.file).sort();
  assert.deepEqual(load, ["assets/Panes-0000aaaa.js", "assets/Shell-B-2HnROo.js", "assets/index-AbC12_-z.js"]);
});

test("a build within its budgets passes, and one past a budget says which and by how much", () => {
  const limits = [
    { label: "The entry chunk", start: "index", limit: 700 },
    { label: "The desktop window's first load", start: "Shell", limit: 1000 },
  ];
  assert.deepEqual(checkBudgets(chunks, limits), {
    sizes: [
      { label: "The entry chunk", size: 600 },
      { label: "The desktop window's first load", size: 1000 },
    ],
    over: [],
  });
  const tight = checkBudgets(chunks, [{ label: "The entry chunk", start: "index", limit: 512 }]);
  assert.deepEqual(tight.over, ["The entry chunk is 0.6 KB compressed, past its budget of 0.5 KB."]);
});

test("a budget whose chunk was renamed fails rather than passing unmeasured", () => {
  const { over } = checkBudgets(chunks, [{ label: "The phone's first load", start: "PhoneShell", limit: 1 << 20 }]);
  assert.deepEqual(over, ["The phone's first load has no chunk named PhoneShell; the budget needs its new name."]);
});

/** The source files start reaches by imports that are not only types, as the bundler puts them in its first load. */
function staticGraph(start: string): Set<string> {
  const seen = new Set<string>();
  const visit = (path: string) => {
    if (seen.has(path) || !path.startsWith("src/")) return;
    seen.add(path);
    const dir = path.slice(0, path.lastIndexOf("/"));
    for (const m of readWebFile(path).matchAll(/^(?:import|export)\s+(?!type\b)[^;]*?from\s+"(\.[^"]+\.tsx?)"/gm)) {
      const parts = `${dir}/${m[1]}`.split("/");
      const out: string[] = [];
      for (const x of parts) x === ".." ? out.pop() : x !== "." && out.push(x);
      visit(out.join("/"));
    }
  };
  visit(start);
  return seen;
}

test("the phone's first screen does not load the dialogs, the notices or the session actions before it needs them", () => {
  const first = staticGraph("src/phone/app/PhoneShell.tsx");
  assert.ok(first.has("src/phone/sessions/Roster.tsx"), "the walk follows the imports");
  for (const later of ["src/app/Overlays.tsx", "src/app/views.ts", "src/sessions/actions.ts"]) assert.equal(first.has(later), false, `${later} loads later`);
});
