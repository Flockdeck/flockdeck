import { test } from "node:test";
import assert from "node:assert/strict";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Controller } from "../src/app/controller.ts";
import { find, tabId } from "../src/app/layout.ts";
import { fileKey } from "../src/files/buffers.ts";
import { HostError } from "../src/net/transport.ts";
import { tokenIn } from "../src/net/socket.ts";
import { revertText } from "../src/changes/diff.ts";
import { replayGate } from "../src/term/replay.ts";
import { remeasureWhenLoaded } from "../src/term/fonts.ts";

const settle = (ms = 20) => new Promise<void>((r) => setTimeout(r, ms));

async function setup() {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "one\n" });
  const t = createClient(host.connect, { backoff: [0.01] });
  const app = new Controller(t);
  await settle();
  const called = (method: string) => host.calls.filter((c) => c.method === method).length;
  const done = () => (app.dispose(), t.close());
  return { host, p, t, app, called, done };
}

const confirmDialog = (app: Controller) => {
  const d = app.state.dialog;
  assert.ok(d?.kind === "confirm");
  return d;
};

test("a push the host will not send unasked asks, then confirms", async () => {
  const x = await setup();
  x.host.ahead = 1;
  x.host.pushRisk = "push.default would send more than the current branch";
  assert.equal(await x.app.git("push"), false);
  assert.equal(x.host.ahead, 1);
  const d = confirmDialog(x.app);
  assert.match(d.text, /push\.default/);
  await d.run();
  assert.equal(x.host.ahead, 0);
  x.done();
});

test("pull, then push stops when the pull fails and says why", async () => {
  const x = await setup();
  x.host.pullError = "fatal: Not possible to fast-forward";
  await x.app.pullThenPush();
  assert.equal(x.called("vcs.push"), 0);
  assert.match(x.app.state.gitError ?? "", /fast-forward/);
  x.done();
});

test("the commit being written does not follow to another checkout or project", async () => {
  const x = await setup();
  const other = x.host.addProject("ferry", "/f", {});
  await x.app.reload();
  const write = () => x.app.store.set({ commitMessage: "m", unchecked: new Set(["a.txt"]) });
  const clean = () => assert.deepEqual([x.app.state.commitMessage, x.app.state.unchecked.size], ["", 0]);
  write();
  x.app.setCheckout("/o-tree");
  clean();
  write();
  x.app.switchProject(other.id);
  clean();
  x.done();
});

test("diff tabs close once their change is committed, compare tabs once chosen", async () => {
  const x = await setup();
  x.host.changes.set(x.p.id, [{ path: "a.txt", index: ".", worktree: "M", conflict: false }]);
  await x.app.refreshStatus();
  const diff = { kind: "diff", path: "a.txt", checkout: "" } as const;
  const compare = { kind: "compare", path: "a.txt", checkout: "" } as const;
  x.app.open(diff);
  x.host.changes.set(x.p.id, []);
  await x.app.refreshStatus();
  assert.equal(find(x.app.state.layout, tabId(diff)), undefined);

  const ref = x.app.fileRef(compare);
  await x.app.buffers.open(ref);
  x.app.buffers.edit(fileKey(ref), "mine\n");
  x.host.touch(x.p.id, "a.txt", "theirs\n");
  await x.app.buffers.changedOnDisk(fileKey(ref));
  x.app.open(compare);
  assert.ok(find(x.app.state.layout, tabId(compare)));
  await x.app.buffers.keepMine(fileKey(ref));
  assert.equal(find(x.app.state.layout, tabId(compare)), undefined);
  x.done();
});

test("closing a project with things running asks, with the counts", async () => {
  const x = await setup();
  x.host.addSession(x.p.id, "work");
  // Stopped, so not counted as running, and ended with the rest.
  x.host.addSession(x.p.id, "done", { state: "exited" });
  await x.t.call("term.open", { projectId: x.p.id, checkout: "", cols: 80, rows: 8 });
  await x.app.loadSessions();
  await x.app.closeProject(x.p.id);
  assert.equal(x.called("projects.close"), 0);
  const d = confirmDialog(x.app);
  assert.match(d.text, /1 Claude session and 1 shell/);
  await d.other!.run();
  assert.equal(x.called("sessions.end"), 2);
  assert.ok(!x.app.state.sessions?.some((s) => s.projectId === x.p.id), "a session of the closed project is still listed");
  assert.equal(x.called("term.close"), 1);
  assert.equal(x.called("projects.close"), 1);
  x.done();
});

test("a restarted host leaves the unsaved text, and a new key reconnects", async () => {
  const x = await setup();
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

test("a new address is taken only for this page", () => {
  assert.equal(tokenIn(" http://127.0.0.1:5/#token=abc ", "http://127.0.0.1:5"), "abc");
  assert.equal(tokenIn("http://127.0.0.1:6/#token=abc", "http://127.0.0.1:5"), undefined);
  assert.equal(tokenIn("abc", "http://127.0.0.1:5"), undefined);
});

for (const [name, failure] of [
  ["grew past the limit", new HostError("too_large", "the file is over 5 MB")],
  ["cannot be read", new HostError("invalid", "permission denied")],
] as const) {
  test(`a save of a file that ${name} is not silent`, async () => {
    const x = await setup();
    const ref = x.app.fileRef({ path: "a.txt", checkout: "" });
    const key = fileKey(ref);
    await x.app.buffers.open(ref);
    x.app.buffers.edit(key, "mine\n");
    const call = x.t.call.bind(x.t);
    x.t.call = ((method: any, params: any) => {
      if (method === "files.read") return Promise.reject(failure);
      if (method === "files.write") return Promise.reject(new HostError("conflict", "the file changed on disk"));
      return call(method, params);
    }) as typeof x.t.call;
    assert.equal(await x.app.buffers.save(key), false);
    const b = x.app.buffers.get(key)!;
    assert.equal(b.disk?.why, failure.message);
    assert.equal(b.text, "mine\n");
    assert.equal(await x.app.buffers.keepMine(key), false);
    x.done();
  });
}

test("a file that became binary is not shown as deleted", async () => {
  const x = await setup();
  const ref = x.app.fileRef({ path: "a.txt", checkout: "" });
  const key = fileKey(ref);
  await x.app.buffers.open(ref);
  x.app.buffers.edit(key, "mine\n");
  x.host.touch(x.p.id, "a.txt", "\0\0");
  await x.app.buffers.changedOnDisk(key);
  assert.match(x.app.buffers.get(key)!.disk?.why ?? "", /text/);
  assert.notEqual(x.app.buffers.get(key)!.disk?.version, "");
  x.done();
});

test("input stays held until the whole replay is written", () => {
  const gate = replayGate(100);
  gate.written(64);
  assert.ok(gate.replaying);
  gate.written(36);
  assert.ok(!gate.replaying);
  assert.ok(!replayGate(0).replaying);
});

test("reverting says what is lost, and keeps what is not committed", () => {
  const added = revertText({ path: "n", index: "A", worktree: ".", conflict: false });
  assert.equal(added.action, "Unstage");
  assert.match(added.text, /stays on disk/);
  assert.match(revertText({ path: "n", index: "R", worktree: ".", from: "o", conflict: false }).text, /o is restored/);
  assert.equal(revertText({ path: "n", index: "?", worktree: "?", conflict: false }).action, "Delete");
});

test("a terminal is measured again once its font has loaded", async () => {
  const set: string[] = [];
  let family = '"Red Hat Mono", Consolas, monospace';
  const options = {
    fontSize: 12.5,
    get fontFamily() {
      return family;
    },
    set fontFamily(v: string) {
      set.push((family = v));
    },
  };
  let loaded = () => {};
  const asked: string[] = [];
  const done = remeasureWhenLoaded({ load: (f) => (asked.push(f), new Promise<void>((r) => (loaded = r))) }, options);
  assert.deepEqual(asked, ['12.5px "Red Hat Mono", Consolas, monospace']);
  assert.deepEqual(set, []);
  loaded();
  await done;
  // xterm ignores an option set to what it already is.
  assert.deepEqual(set, ["monospace", '"Red Hat Mono", Consolas, monospace']);
});
