// Pairing and granting access, as the desk shows them.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { Grant } from "../src/devices/Grant.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { button, mount, settled } from "./dom.ts";

test("a pairing link the browser will not copy says so", async (t) => {
  const app = new Controller(createClient(new FakeHost().connect), memoryStorage());
  t.after(() => app.dispose());
  const call = app.transport.call.bind(app.transport);
  app.transport.call = (async (method: string, params: unknown) =>
    method === "devices.startPairing" ? { url: "https://pair.example/#k" } : call(method as never, params as never)) as typeof call;
  const was = Object.getOwnPropertyDescriptor(navigator, "clipboard");
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: async () => Promise.reject(new Error("denied")) } });
  t.after(() => (was ? Object.defineProperty(navigator, "clipboard", was) : delete (navigator as { clipboard?: unknown }).clipboard));
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Grant, { ask: { kind: "link" }, onClose: () => {} })));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Make link").click());
  await settled(() => button(view.root, "Copy").click());
  assert.match(view.root.textContent ?? "", /The browser did not allow copying/);
});
