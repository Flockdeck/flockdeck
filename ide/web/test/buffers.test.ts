// A file's buffer: opening, editing and saving it, and what it keeps when the
// file changes on disk or a save fails.
import { capital } from "../src/app/text.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { render } from "preact-render-to-string";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { Changed } from "../src/files/Changed.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { HostError } from "../src/net/transport.ts";
import { Buffers, fileKey, isDirty } from "../src/files/buffers.ts";
import { fakeDesk } from "./fakedesk.ts";
import { button, mount, settled, until } from "./dom.ts";
import { holdNext } from "./hold.ts";

async function setup() {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "one\n" });
  const t = createClient(host.connect);
  await new Promise<void>((r) => t.watchState((s) => s.status === "connected" && r()));
  const buffers = new Buffers(t);
  const ref = { projectId: p.id, checkout: "", path: "a.txt" };
  const key = fileKey(ref);
  await buffers.open(ref);
  const disk = () => host.files.get(p.id)!.get("a.txt")?.text;
  return { host, p, t, buffers, key, disk, get: () => buffers.get(key)! };
}

test("open, edit, save", async () => {
  const x = await setup();
  assert.equal(x.get().text, "one\n");
  x.buffers.edit(x.key, "two\n");
  assert.ok(isDirty(x.get()));
  assert.ok(await x.buffers.save(x.key));
  assert.equal(x.disk(), "two\n");
  assert.ok(!isDirty(x.get()));
  x.buffers.edit(x.key, "three\n");
  assert.ok(await x.buffers.save(x.key), "the version after a save is current");
  x.t.close();
});

test("a clean file follows the disk; a changed one never does", async () => {
  const x = await setup();
  x.host.touch(x.p.id, "a.txt", "disk\n");
  await x.buffers.changedOnDisk(x.key);
  assert.equal(x.get().text, "disk\n");
  assert.equal(x.get().revision, 1);

  x.buffers.edit(x.key, "mine\n");
  x.host.touch(x.p.id, "a.txt", "theirs\n");
  await x.buffers.changedOnDisk(x.key);
  assert.equal(x.get().text, "mine\n");
  assert.equal(x.get().disk?.text, "theirs\n");
  assert.equal(await x.buffers.save(x.key), false, "no save while undecided");
  assert.equal(x.disk(), "theirs\n");
  x.t.close();
});

test("a save the host refuses keeps the text and shows the disk", async () => {
  const x = await setup();
  x.buffers.edit(x.key, "mine\n");
  x.host.files.get(x.p.id)!.set("a.txt", { text: "theirs\n", version: 9 }); // no event
  assert.equal(await x.buffers.save(x.key), false);
  assert.equal(x.get().text, "mine\n");
  assert.equal(x.get().disk?.text, "theirs\n");
  assert.ok(await x.buffers.keepMine(x.key));
  assert.equal(x.disk(), "mine\n");
  x.t.close();
});

test("keep mine saves only over the version shown", async () => {
  const x = await setup();
  x.buffers.edit(x.key, "mine\n");
  x.host.touch(x.p.id, "a.txt", "theirs\n");
  await x.buffers.changedOnDisk(x.key);
  x.host.touch(x.p.id, "a.txt", "newer\n");
  assert.equal(await x.buffers.keepMine(x.key), false);
  assert.equal(x.disk(), "newer\n");
  assert.equal(x.get().disk?.text, "newer\n");
  x.buffers.takeTheirs(x.key);
  assert.equal(x.get().text, "newer\n");
  assert.ok(!isDirty(x.get()));
  x.t.close();
});

test("a deleted file with unsaved text keeps the text", async () => {
  const x = await setup();
  x.buffers.edit(x.key, "mine\n");
  x.host.files.get(x.p.id)!.delete("a.txt");
  await x.buffers.changedOnDisk(x.key);
  assert.equal(x.get().text, "mine\n");
  assert.deepEqual(x.get().disk, { text: undefined, version: "" });
  assert.ok(await x.buffers.keepMine(x.key));
  assert.equal(x.disk(), "mine\n");
  x.t.close();
});

test("a file that could not be edited is read again when it changes", async () => {
  const x = await setup();
  x.host.touch(x.p.id, "a.txt", "a\0b");
  await x.buffers.changedOnDisk(x.key);
  assert.equal(x.get().status, "binary");
  // Rewritten as text: it can be edited now, without closing the tab.
  x.host.touch(x.p.id, "a.txt", "text again\n");
  await x.buffers.changedOnDisk(x.key);
  assert.equal(x.get().status, "ready");
  assert.equal(x.get().text, "text again\n");
  assert.ok(!isDirty(x.get()));

  // One that was gone comes back.
  x.host.files.get(x.p.id)!.delete("a.txt");
  const ref = { projectId: x.p.id, checkout: "", path: "a.txt" };
  x.buffers.forget(x.key);
  await x.buffers.open(ref);
  assert.equal(x.get().status, "error");
  x.host.touch(x.p.id, "a.txt", "back\n");
  await x.buffers.changedOnDisk(x.key);
  assert.equal(x.get().text, "back\n");
  x.t.close();
});

test("a deleted file says what was lost, and closing it leaves no tab waiting", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "one\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await new Promise((r) => setTimeout(r, 30));
  const tab = { kind: "file" as const, path: "a.txt", checkout: "" };
  app.open(tab);
  const key = fileKey(app.fileRef(tab));
  await app.buffers.open(app.fileRef(tab));
  host.files.get(p.id)!.delete("a.txt");
  await app.buffers.changedOnDisk(key);
  const banner = () => render(h(App.Provider, { value: app }, h(Changed, { tabKey: key, buffer: app.buffers.get(key)!, tab })));
  // Clean: nothing of the user's is at stake.
  assert.match(banner(), /The file was deleted\./);
  assert.doesNotMatch(banner(), /unsaved/);
  app.buffers.edit(key, "mine\n");
  assert.match(banner(), /deleted while you had unsaved edits/);
  app.pathMoved("", "a.txt");
  assert.equal(app.state.layout.groups.flatMap((g) => g.tabs).length, 0);
  assert.equal(app.buffers.get(key), undefined);
  app.dispose();
});

for (const [name, failure] of [
  ["grew past the limit", new HostError("too_large", "the file is over 5 MB")],
  ["cannot be read", new HostError("invalid", "permission denied")],
] as const) {
  test(`a save of a file that ${name} is not silent`, async () => {
    const x = await fakeDesk();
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
    assert.equal(b.disk?.why, capital(failure.message));
    assert.equal(b.text, "mine\n");
    assert.equal(await x.app.buffers.keepMine(key), false);
    x.done();
  });
}

test("a file that became binary is not shown as deleted", async () => {
  const x = await fakeDesk();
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

test("a read that ends short of the size the host gave is not opened, so it cannot be saved over the file", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "the whole file\n" });
  const t = createClient(host.connect);
  await new Promise<void>((r) => t.watchState((s) => s.status === "connected" && r()));
  // The stream carries less than the answer said, as a cut-short read would.
  const short = Object.create(t) as typeof t;
  short.call = (async (method: string, params: never) => {
    const r = (await t.call(method as never, params)) as { size?: number };
    return method === "files.read" ? { ...r, size: r.size! + 4 } : r;
  }) as typeof t.call;
  const buffers = new Buffers(short);
  const ref = { projectId: p.id, checkout: "", path: "a.txt" };
  await buffers.open(ref);
  const b = buffers.get(fileKey(ref))!;
  assert.equal(b.status, "error");
  assert.match(b.error!, /cut short/);
  assert.equal(await buffers.save(fileKey(ref)), false);
  assert.equal(host.files.get(p.id)!.get("a.txt")!.text, "the whole file\n");
  t.close();
});

test("a project that formats on save reformats a changed file before it is written; otherwise it is written as typed", async () => {
  const x = await fakeDesk();
  x.host.touch(x.p.id, "b.ts", "let a = 1;\n");
  const key = fileKey({ projectId: x.p.id, checkout: "", path: "b.ts" });
  await x.app.buffers.open({ projectId: x.p.id, checkout: "", path: "b.ts" });
  const disk = () => x.host.files.get(x.p.id)!.get("b.ts")!.text;

  x.app.buffers.edit(key, "let a = 2;   \n");
  assert.ok(await x.app.save(key));
  assert.equal(disk(), "let a = 2;   \n", "formatted with the setting off");

  x.app.replaceProject(await x.app.transport.call("projects.setFormatOnSave", { projectId: x.p.id, on: true }));
  x.app.buffers.edit(key, "let a = 3;   \n");
  assert.ok(await x.app.save(key));
  assert.equal(disk(), "let a = 3;\n");
  assert.equal(x.app.buffers.get(key)!.text, "let a = 3;\n", "the editor shows what was written");

  // The server may hold an older text: its edits are not made, and the file is saved as typed.
  x.host.failing.add("lsp.sync");
  x.app.buffers.edit(key, "let a = 4;   \n");
  assert.ok(await x.app.save(key));
  assert.equal(disk(), "let a = 4;   \n");
  assert.match(x.app.state.toast!.text, /Not formatted: the language server has not caught up with the file yet\. Try again in a moment/);
  x.done();
});

test("taking the disk version over unsaved text says so, and Undo puts the text back unsaved", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "first\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const ref = { projectId: p.id, checkout: "", path: "a.txt" };
  const key = fileKey(ref);
  await app.buffers.open(ref);
  app.buffers.edit(key, "mine\n");
  host.touch(p.id, "a.txt", "theirs\n");
  await app.buffers.changedOnDisk(key);
  const view = await mount(h(App.Provider, { value: app }, h(Changed, { tabKey: key, buffer: app.buffers.get(key)!, tab: { path: "a.txt", checkout: "" } })));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Use disk version").click());
  assert.equal(app.buffers.get(key)!.text, "theirs\n");
  const toast = app.state.toast!;
  assert.equal(toast.text, "Your unsaved text was replaced by the disk version");
  toast.action!.run();
  assert.equal(app.buffers.get(key)!.text, "mine\n");
  assert.ok(isDirty(app.buffers.get(key)!), "back as unsaved edits over the disk version");
  assert.equal(app.buffers.get(key)!.saved, "theirs\n");
});

test("a deleted file is taken as renamed only to a path with exactly the text it had on disk", async () => {
  const x = await setup();
  const files = x.host.files.get(x.p.id)!;
  files.set("near.txt", { text: "one more\n", version: 1 });
  files.set("b.txt", { text: "one\n", version: 1 });
  files.delete("a.txt");
  await x.buffers.changedOnDisk(x.key);
  assert.equal(await x.buffers.renamedTo(x.key, ["a.txt", "near.txt"]), undefined, "not text that only looks like it");
  assert.equal(await x.buffers.renamedTo(x.key, ["near.txt", "a.txt", "b.txt"]), "b.txt");
  x.buffers.edit(x.key, "mine\n");
  assert.equal(await x.buffers.renamedTo(x.key, ["b.txt"]), "b.txt", "found with unsaved edits too, by the text read from disk");
  x.t.close();
});

test("Merge keeps the unsaved edits and the disk's changes to other lines, unsaved, over the disk version, with Undo", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "a\nb\nc\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const ref = { projectId: p.id, checkout: "", path: "a.txt" };
  const key = fileKey(ref);
  await app.buffers.open(ref);
  app.buffers.edit(key, "A\nb\nc\n");
  host.touch(p.id, "a.txt", "a\nb\nC\n");
  await app.buffers.changedOnDisk(key);
  const view = await mount(h(App.Provider, { value: app }, h(Changed, { tabKey: key, buffer: app.buffers.get(key)!, tab: { path: "a.txt", checkout: "" } })));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Merge").click());
  await until(() => !app.buffers.get(key)!.disk);
  const b = app.buffers.get(key)!;
  assert.equal(b.text, "A\nb\nC\n");
  assert.equal(b.saved, "a\nb\nC\n", "a save goes over the disk version");
  assert.ok(isDirty(b) && !b.merging);
  assert.equal(app.state.toast?.text, "Merged your unsaved text with the disk version. Check it, then save");
  assert.ok(await app.buffers.save(key));
  assert.equal(host.files.get(p.id)!.get("a.txt")!.text, "A\nb\nC\n");
});

test("a merge with conflicts holds the save until Done, and Cancel puts the unsaved text back", async () => {
  const x = await setup();
  x.buffers.edit(x.key, "mine\n");
  x.host.touch(x.p.id, "a.txt", "theirs\n");
  await x.buffers.changedOnDisk(x.key);
  assert.equal(await x.buffers.merge(x.key), 1);
  assert.match(x.get().text, /^<<<<<<< Your unsaved text\nmine\n\|\|\|\|\|\|\| As you opened it\none\n=======\ntheirs\n>>>>>>> On disk\n$/);
  assert.equal(await x.buffers.save(x.key), false);
  assert.equal(x.disk(), "theirs\n", "no markers reach the disk");
  x.buffers.cancelMerge(x.key);
  assert.equal(x.get().text, "mine\n");
  assert.equal(x.get().saved, "theirs\n");
  assert.ok(await x.buffers.save(x.key), "saved over the disk version it was merged with");
  assert.equal(x.disk(), "mine\n");
  x.t.close();
});

test("a save the lost connection stopped says so and goes once the connection is back", async () => {
  const x = await setup();
  x.buffers.edit(x.key, "two\n");
  x.host.down = true;
  x.host.disconnect();
  await until(() => x.t.state.status !== "connected");
  assert.equal(await x.buffers.save(x.key), false);
  assert.equal(x.get().saveError, "Not saved yet: the connection is lost. It is saved once it is back.");
  assert.equal(x.disk(), "one\n");
  x.host.down = false;
  x.t.retryNow();
  await until(() => x.disk() === "two\n");
  await until(() => !isDirty(x.get()) && x.get().saveError === undefined);
  x.t.close();
});

// Reads of a file overlap after changes on disk or a reconnect: one the same
// as before comes at once, one with text once its text is through. The older
// read's text must not replace the newer.
test("a file read again while an older read is on its way keeps the newer text", async () => {
  const x = await setup();
  x.host.touch(x.p.id, "a.txt", "two\n");
  const release = holdNext(x.t, "files.read");
  const older = x.buffers.changedOnDisk(x.key);
  await settled();
  x.host.touch(x.p.id, "a.txt", "three\n");
  await x.buffers.changedOnDisk(x.key);
  assert.equal(x.get().text, "three\n");
  release();
  await older;
  assert.equal(x.get().text, "three\n");
  assert.equal(x.get().version, x.host.files.get(x.p.id)!.get("a.txt")!.version.toString());
});
