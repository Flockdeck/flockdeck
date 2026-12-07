import { test } from "node:test";
import assert from "node:assert/strict";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { lineQuery, rank, sections, textSearch } from "../src/search/search.ts";
import type { SearchHit } from "../../proto/ts/proto.ts";

test("names matching the file name come first", () => {
  const got = rank("sub", ["sub/other.ts", "src/checkout/submit.ts", "src/s-u-b.ts", "no.ts"], (x) => x);
  assert.deepEqual(got, ["src/checkout/submit.ts", "sub/other.ts", "src/s-u-b.ts"]);
  assert.equal(lineQuery(":42"), 42);
  assert.equal(lineQuery("a:42"), undefined);
});

test("text search streams its hits and stops at the cap", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "needle\n".repeat(600) });
  const t = createClient(host.connect);
  await new Promise<void>((r) => t.watchState((s) => s.status === "connected" && r()));
  const hits = await new Promise<SearchHit[]>((resolve) => {
    textSearch(t, { projectId: p.id, checkout: "", query: "needle", caseSensitive: false }, (h, state) => {
      if (state === "done") resolve(h);
    });
  });
  assert.equal(hits.length, 500);
  assert.equal(hits[0]!.line, 1);
  t.close();
});

test("the section with the best match comes first", () => {
  // Seen in the real Claude test: "Sign in" put a session whose name only
  // had the letters in order above the Sign in to Claude action.
  const sessions = ["Reply with the single word pong and nothing else"];
  const actions = ["New session", "Sign in to Claude"];
  const got = sections("Sign in", [
    { items: sessions, text: (x: string) => x, rows: (l: string[]) => l.map((x) => `session: ${x}`) },
    { items: actions, text: (x: string) => x, rows: (l: string[]) => l.map((x) => `action: ${x}`) },
  ]);
  assert.deepEqual(got, ["action: Sign in to Claude", "session: Reply with the single word pong and nothing else"]);
  // Equal matches keep the given order.
  const tie = sections("a", [
    { items: ["a1"], text: (x: string) => x, rows: (l: string[]) => l },
    { items: ["a2"], text: (x: string) => x, rows: (l: string[]) => l },
  ]);
  assert.deepEqual(tie, ["a1", "a2"]);
});
