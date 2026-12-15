// The connection to the host: frames and large bodies, reconnecting, a refused
// token, events, and the address a page takes its token from.
import { test } from "node:test";
import assert from "node:assert/strict";
import { fileKey } from "../src/files/buffers.ts";
import { createClient, type SocketHandlers } from "../src/net/client.ts";
import { textSearch } from "../src/search/search.ts";
import { FakeHost } from "../src/net/fake.ts";
import { decodeFrame, encodeFrame } from "../src/net/frames.ts";
import { tokenIn } from "../src/net/socket.ts";
import { MaxControl, MaxData } from "../../proto/ts/proto.ts";
import { retryOnReturn } from "../src/net/wake.ts";
import { HostError, readAll, writeAll, type ConnectionState, type Transport } from "../src/net/transport.ts";
import { fakeDesk, settle } from "./fakedesk.ts";

const until = (t: Transport, status: ConnectionState["status"]) =>
  new Promise<void>((resolve) => {
    if (t.state.status === status) return resolve();
    const off = t.watchState((s) => s.status === status && (off(), resolve()));
  });

async function connected(host: Pick<FakeHost, "connect">) {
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
  // Larger than the host reads, which closes the connection (proto/frame.go).
  assert.equal(decodeFrame(encodeFrame(1, 0, new Uint8Array(MaxControl + 1))), undefined);
  assert.equal(decodeFrame(encodeFrame(2, 7, new Uint8Array(MaxData + 1))), undefined);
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

// A connection keeps a stream until both sides have closed it, and a replaced
// one waits for its streams before it closes. Reads and searches once left
// theirs open, and each stayed in memory until the window reconnected.
test("streams read to their end are let go", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "needle\n", "b.txt": "needle\n" });
  const sockets: { handlers: SocketHandlers; closed: boolean }[] = [];
  const t = createClient((handlers) => {
    const s = { handlers, closed: false };
    sockets.push(s);
    const inner = host.connect(handlers);
    return { send: (b) => inner.send(b), close: () => ((s.closed = true), inner.close()) };
  }, { drainSeconds: 30 });
  await until(t, "connected");
  for (const path of ["a.txt", "b.txt", "a.txt"]) {
    const r = await t.call("files.read", { projectId: p.id, path });
    await readAll(t.stream(r.stream));
  }
  await new Promise<void>((resolve) =>
    textSearch(t, { projectId: p.id, checkout: "", query: "needle", caseSensitive: false }, (_, state) => state === "done" && resolve()),
  );
  const first = t.state;
  sockets[0]!.handlers.replace!();
  await new Promise<void>((resolve) => {
    const off = t.watchState((s) => s !== first && (off(), resolve()));
  });
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(sockets[0]!.closed, true, "the replaced connection held a stream");
  t.close();
});

test("a network change that wakes the page several times at once asks once whether the connection works", async () => {
  const host = new FakeHost();
  const t = createClient(host.connect, { quietSeconds: 0 });
  await until(t, "connected");
  host.calls.length = 0;
  for (let i = 0; i < 3; i++) t.retryNow();
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(host.calls.filter((c) => c.method === "projects.list").length, 1);
  t.retryNow();
  await new Promise((r) => setTimeout(r, 50));
  assert.equal(host.calls.filter((c) => c.method === "projects.list").length, 2, "and again once answered");
  t.close();
});

// A body within the window can arrive, close and all, before it is read: the
// buffer of a 200 KB file once got only its first 64 KiB.
test("a body that has ended before it is read arrives whole", async () => {
  const host = new FakeHost();
  const body = "z".repeat(200_000);
  const p = host.addProject("orchard", "/o", { "a.txt": body });
  const t = await connected(host);
  const r = await t.call("files.read", { projectId: p.id, path: "a.txt" });
  await settle();
  assert.equal((await readAll(t.stream(r.stream))).length, body.length);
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

test("a call too large for one frame is refused here, and the connection it would have broken stays up", async () => {
  const host = new FakeHost();
  const t = await connected(host);
  await assert.rejects(t.call("term.input", { id: "t-1", data: "x".repeat(MaxControl) }), (e: HostError) => e.code === "too_large");
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(t.state.status, "connected");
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

test("a restarted host leaves the unsaved text, and a new key reconnects", async () => {
  const x = await fakeDesk();
  const ref = x.app.fileRef({ path: "a.txt", checkout: "" });
  await x.app.buffers.open(ref);
  x.app.buffers.edit(fileKey(ref), "mine\n");
  x.host.refuseToken = true;
  x.host.disconnect();
  await settle(60);
  assert.equal(x.t.state.status, "unauthorized");
  assert.match(x.app.buffers.unsavedText(), /mine/);
  x.host.refuseToken = false;
  x.t.retryNow();
  await settle();
  assert.equal(x.t.state.status, "connected");
  assert.equal(x.app.buffers.get(fileKey(ref))!.text, "mine\n");
  x.done();
});

test("a lost connection is tried again at once when the page is shown or the network returns, not after the back-off", async () => {
  const host = new FakeHost();
  const t = createClient(host.connect, { backoff: [600] });
  await until(t, "connected");
  const document = Object.assign(new EventTarget(), { visibilityState: "hidden" });
  const page = Object.assign(new EventTarget(), { document });
  const stop = retryOnReturn(page, () => t.retryNow());
  const lose = async () => {
    host.down = true;
    host.disconnect();
    await until(t, "disconnected");
    host.down = false;
  };
  await lose();
  // Still hidden: nothing to do yet.
  document.dispatchEvent(new Event("visibilitychange"));
  await settle();
  assert.equal(t.state.status, "disconnected");
  document.visibilityState = "visible";
  document.dispatchEvent(new Event("visibilitychange"));
  await until(t, "connected");
  for (const back of ["online", "pageshow"]) {
    await lose();
    page.dispatchEvent(new Event(back));
    await until(t, "connected");
  }
  stop();
  await lose();
  page.dispatchEvent(new Event("online"));
  await settle();
  assert.equal(t.state.status, "disconnected", "nothing listens once stopped");
  t.close();
});

test("a page shown again after a quiet spell finds a connection that died without closing and starts a new one", async () => {
  const host = new FakeHost();
  const t = createClient(host.connect, { backoff: [600], quietSeconds: 0, probeSeconds: 0.02 });
  await until(t, "connected");
  // A live connection that answers is kept.
  const before = host.calls.length;
  t.retryNow();
  await settle(60);
  assert.equal(t.state.status, "connected");
  assert.ok(host.calls.length > before, "the host was asked");
  // One that answers nothing is given up on, and the next try is at once.
  const seen: string[] = [];
  t.watchState((s) => seen.push(s.status));
  host.goSilent();
  t.retryNow();
  await until(t, "disconnected");
  t.retryNow();
  await until(t, "connected");
  assert.deepEqual(seen.slice(0, 3), ["disconnected", "connecting", "connected"]);
  t.close();
});

test("a page shown again soon after it last heard from the host asks nothing", async () => {
  const host = new FakeHost();
  const t = createClient(host.connect, { quietSeconds: 60 });
  await until(t, "connected");
  const before = host.calls.length;
  t.retryNow();
  await settle(30);
  assert.equal(host.calls.length, before);
  t.close();
});

test("a new address is taken only for this page", () => {
  assert.equal(tokenIn(" http://127.0.0.1:5/#token=abc ", "http://127.0.0.1:5"), "abc");
  assert.equal(tokenIn("http://127.0.0.1:6/#token=abc", "http://127.0.0.1:5"), undefined);
  assert.equal(tokenIn("abc", "http://127.0.0.1:5"), undefined);
});
