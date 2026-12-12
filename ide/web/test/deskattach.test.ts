// The desktop window's models are attached by the desktop window as it first
// draws. A window that was a phone until then has them catch up.
import { test } from "node:test";
import assert from "node:assert/strict";
import { Controller } from "../src/app/controller.ts";
import { Desk } from "../src/desk/desk.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { settle } from "./fakedesk.ts";
import { until } from "./dom.ts";

test("a window without the desktop window has no desk, and says so if one is asked for", async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o");
  const app = new Controller(createClient(host.connect));
  t.after(() => app.dispose());
  await settle();
  assert.equal(app.state.projectId !== undefined, true, "the window opened its project without a desk");
  assert.throws(() => app.desk, /attached by the desktop window/);
});

test("a desk attached after the window opened its project reads that project's runs and templates, once", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  host.runs.set(p.id, [{ id: "r1", name: "Serve", command: "npm start" }]);
  const app = new Controller(createClient(host.connect));
  t.after(() => app.dispose());
  await settle();
  const called = (method: string) => host.calls.filter((c) => c.method === method).length;
  assert.equal(called("runs.list"), 0, "a phone does not read run configurations");
  const desk = app.attachDesk((h) => new Desk(h));
  assert.equal(app.attachDesk((h) => new Desk(h)), desk, "a second attach keeps the first desk");
  await until(() => app.state.runs.length === 1);
  assert.equal(app.state.runs[0]!.name, "Serve");
  assert.equal(called("runs.list"), 1);
  assert.equal(called("templates.list"), 1);
  // Events reach the desk from then on.
  await app.transport.call("runs.save", { projectId: p.id, run: { id: "", name: "Test", command: "npm test" } });
  await until(() => app.state.runs.length === 2);
});
