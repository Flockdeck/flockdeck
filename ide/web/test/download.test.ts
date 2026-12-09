import { test } from "node:test";
import assert from "node:assert/strict";
import { download } from "../src/files/download.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";

test("a download is the file's bytes", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "hello" });
  const t = createClient(host.connect);
  await new Promise<void>((r) => t.watchState((s) => s.status === "connected" && r()));
  const bytes = await download(t, { projectId: p.id, checkout: "", path: "a.txt" });
  assert.equal(new TextDecoder().decode(bytes), "hello");
  t.close();
});
