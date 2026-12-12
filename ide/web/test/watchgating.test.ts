// A Watch device sees no action it cannot take: the session menu leaves out
// the Owner's items, the Tests view its buttons, and Run configurations its
// offers of commands.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { sessionMenu } from "../src/sessions/actions.ts";
import { TestsDock } from "../src/testing/TestsDock.tsx";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

async function watching(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  host.role = "watch";
  const p = host.addProject("orchard", "/o");
  const s = host.addSession(p.id, "Lead", { state: "idle" });
  const app = new Controller(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 1);
  return { host, app, session: app.state.sessions!.find((x) => x.id === s.id)! };
}

test("the session menu marks every action that changes the session as an Owner's", { timeout: 20000 }, async (t) => {
  const { app, session } = await watching(t);
  const shown = sessionMenu(app, session).filter((i) => !i.owner).map((i) => i.label);
  assert.deepEqual(shown, ["Session info", "What it did on its branch", "Find in terminal"]);
});

test("a Watch window's Tests view has no Rerun, Stop or History", { timeout: 20000 }, async (t) => {
  const { app } = await watching(t);
  const view = await mount(h(App.Provider, { value: app }, h(TestsDock, null)));
  t.after(() => view.unmount());
  await settled();
  const labels = [...view.root.querySelectorAll("button")].map((b) => b.textContent);
  for (const l of ["Rerun", "Rerun failed", "Stop", "History"]) assert.ok(!labels.includes(l), `${l} is shown`);
});
