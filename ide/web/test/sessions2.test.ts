// What a user of several sessions has to find, order and drive them: pins,
// keys to switch, what each changed, prompts queued for later, and the
// transcripts to search and export.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { SessionsTool } from "../src/sessions/Sessions.tsx";
import { sessionMenu } from "../src/sessions/actions.ts";
import { Roster } from "../src/phone/sessions/Roster.tsx";
import { mount, settled, until } from "./dom.ts";

test("a pinned session is listed first on the desk and the phone, and every device is told", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Docs");
  const later = host.addSession(p.id, "Login");
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {}), h(Roster, { onOpen: () => {}, onBranch: () => {}, onStart: () => {} })));
  t.after(() => view.unmount());
  const desk = () => [...view.root.querySelectorAll(".session-row .list-title")].map((r) => r.textContent);
  const phone = () => [...view.root.querySelectorAll(".phone-row b")].map((r) => r.textContent);
  await until(() => desk().length === 2);
  assert.deepEqual(desk(), ["Docs", "Login"]);
  const pin = sessionMenu(app, app.state.sessions!.find((s) => s.id === later.id)!).find((m) => m.label === "Pin to top")!;
  await settled(() => pin.run());
  await until(() => desk()[0] === "Login (pinned)");
  assert.deepEqual(desk(), ["Login (pinned)", "Docs"]);
  assert.equal(phone()[0], "Login (pinned)");
  assert.deepEqual(host.calls.filter((c) => c.method === "sessions.pin").map((c) => c.params), [{ id: later.id, pinned: true }]);
  const unpin = sessionMenu(app, app.state.sessions!.find((s) => s.id === later.id)!).find((m) => m.label === "Unpin")!;
  await settled(() => unpin.run());
  await until(() => desk()[1] === "Login");
});
