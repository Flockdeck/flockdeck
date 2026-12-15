// A window names the events it has listeners for, and the host sends it only
// those: a phone is not sent the editor's, the debugger's or the runs'.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { PhoneShell } from "../src/phone/app/PhoneShell.tsx";
import { mount, until, window } from "./dom.ts";
import { deskController } from "./deskapp.ts";

const editorEvents = ["lsp.diagnostics", "lsp.status", "debug.state", "debug.breakpointsChanged", "runs.changed", "tests.changed", "templates.changed"];

test("a phone names the events it reads, and not the editor's", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  host.addProject("orchard", "/o", {});
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  await until(() => host.wanted[0] !== undefined);
  const wanted = host.wanted[0]!;
  for (const e of ["session.changed", "request.opened", "usage.changed", "files.changed"]) assert.ok(wanted.has(e), e);
  assert.deepEqual(editorEvents.filter((e) => wanted.has(e)), []);
});

test("an event that gets its first listener later is named then", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const transport = createClient(host.connect);
  t.after(() => transport.close());
  transport.on("session.changed", () => {});
  await until(() => host.wanted[0]?.has("session.changed") === true);
  assert.equal(host.wanted[0]!.has("lsp.diagnostics"), false);
  transport.on("lsp.diagnostics", () => {});
  await until(() => host.wanted[0]?.has("lsp.diagnostics") === true);
});

test("an event the host sends in the tick its first listener is added reaches it", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const transport = createClient(host.connect);
  t.after(() => transport.close());
  transport.on("session.changed", () => {});
  await until(() => host.wanted[0]?.has("session.changed") === true);
  const got = new Promise((resolve) => transport.on("lsp.diagnostics", resolve));
  host.emit("lsp.diagnostics", { projectId: "p", checkout: "", path: "a.go", problems: [] } as never);
  assert.equal(((await got) as { path: string }).path, "a.go");
});

test("the desktop window names the editor's events", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => host.wanted[0] !== undefined);
  assert.ok(host.wanted[0]!.has("debug.state"));
});
