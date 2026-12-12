// The desk's controller connected to a fake host with one project, for tests
// that drive the window through its calls.
import assert from "node:assert/strict";
import { Controller } from "../src/app/controller.ts";
import { deskController } from "./deskapp.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";

export const settle = (ms = 20) => new Promise<void>((r) => setTimeout(r, ms));

/** A window on project orchard at /o, which holds a.txt. */
export async function fakeDesk() {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "one\n" });
  const t = createClient(host.connect, { backoff: [0.01] });
  const app = deskController(t);
  await settle();
  const called = (method: string) => host.calls.filter((c) => c.method === method).length;
  const done = () => (app.dispose(), t.close());
  return { host, p, t, app, called, done };
}

/** The confirmation the window shows, which must be there. */
export const confirmDialog = (app: Controller) => {
  const d = app.state.dialog;
  assert.ok(d?.kind === "confirm");
  return d;
};
