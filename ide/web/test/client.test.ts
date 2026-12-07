import { test } from "node:test";
import assert from "node:assert/strict";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { decodeFrame, encodeFrame } from "../src/net/frames.ts";
import { HostError, readAll, writeAll, type ConnectionState, type Transport } from "../src/net/transport.ts";

const until = (t: Transport, status: ConnectionState["status"]) =>
  new Promise<void>((resolve) => {
    if (t.state.status === status) return resolve();
    const off = t.watchState((s) => s.status === status && (off(), resolve()));
  });

async function connected(host: FakeHost) {
  const t = createClient(host.connect, { backoff: [0.01] });
  await until(t, "connected");
  return t;
}

test("frames round trip and malformed ones are refused", () => {
  const f = decodeFrame(encodeFrame(2, 7, new Uint8Array([1, 2])));
  assert.deepEqual([f?.type, f?.stream, [...f!.payload]], [2, 7, [1, 2]]);
  assert.equal(decodeFrame(encodeFrame(1, 3)), undefined);
  assert.equal(decodeFrame(encodeFrame(2, 0)), undefined);
  assert.equal(decodeFrame(encodeFrame(9, 1)), undefined);
});

test("a body larger than the window arrives whole, both ways", async () => {
  const host = new FakeHost();
  const big = "x".repeat(900_000);
  const p = host.addProject("orchard", "/o", { "big.txt": big });
  const t = await connected(host);
  const r = await t.call("files.read", { projectId: p.id, path: "big.txt" });
  assert.equal((await readAll(t.stream(r.stream))).length, big.length);

  const body = new TextEncoder().encode("y".repeat(700_000));
  const w = await t.call("files.write", { projectId: p.id, path: "big.txt", expectedVersion: "1", size: body.length });
  await writeAll(t.stream(w.stream), body);
  assert.equal(host.files.get(p.id)!.get("big.txt")!.text.length, 700_000);
  t.close();
});

test("a save over a newer file is a conflict", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "one" });
  const t = await connected(host);
  const w = await t.call("files.write", { projectId: p.id, path: "a.txt", expectedVersion: "0", size: 1 });
  await assert.rejects(writeAll(t.stream(w.stream), new Uint8Array([65])), (e: HostError) => e.code === "conflict");
  assert.equal(host.files.get(p.id)!.get("a.txt")!.text, "one");
  t.close();
});

test("it reconnects, and calls made while away are refused", async () => {
  const host = new FakeHost();
  const t = await connected(host);
  host.down = true;
  host.disconnect();
  await until(t, "disconnected");
  await assert.rejects(t.call("projects.list", {}), (e: HostError) => e.code === "unavailable");
  host.down = false;
  await until(t, "connected");
  assert.deepEqual(await t.call("projects.list", {}), { projects: [] });
  t.close();
});

test("a refused token stops retrying", async () => {
  const host = new FakeHost();
  host.refuseToken = true;
  const t = createClient(host.connect);
  await until(t, "unauthorized");
});

test("events reach their listeners", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const t = await connected(host);
  const got = new Promise((resolve) => t.on("session.changed", resolve));
  const s = host.addSession(p.id, "one");
  host.setSession(s.id, { state: "waiting" });
  assert.equal((await got as { state: string }).state, "waiting");
  t.close();
});
