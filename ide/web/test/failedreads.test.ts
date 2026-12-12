// A read that fails says so, in place of a list that would wait forever or
// look empty: the conversation search on the phone, and the earlier test runs.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Start } from "../src/phone/start/Start.tsx";
import { TestsDock } from "../src/testing/TestsDock.tsx";
import { button, mount, settled, until } from "./dom.ts";

async function project(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Login");
  host.earlier.push({ conversationId: "c-old", title: "Upload form", updatedAt: "2026-12-01T10:00:00Z" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length);
  app.store.set({ projects: host.projects, projectId: p.id });
  return { host, app };
}

test("a conversation search that fails says why, not that it is still searching", async (t) => {
  const { host, app } = await project(t);
  host.failing.add("sessions.search");
  const view = await mount(h(App.Provider, { value: app }, h(Start, { onStarted: () => {} })));
  t.after(() => view.unmount());
  await settled(() => button(view.root.querySelector(".seg")!, "Earlier").click());
  await until(() => !!view.root.querySelector(".phone-earlier"));
  const field = [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Search conversations")!;
  const input = document.getElementById(field.htmlFor) as HTMLInputElement;
  await settled(() => {
    input.value = "retry";
    input.dispatchEvent(new InputEvent("input", { bubbles: true }));
  });
  await until(() => !!view.root.querySelector("[role=alert]"));
  assert.match(view.root.querySelector("[role=alert]")!.textContent!, /busy/);
  assert.ok(!view.root.textContent!.includes("Searching conversations..."));
});

test("earlier test runs that cannot be read say so, and History reads them again", async (t) => {
  const { host, app } = await project(t);
  host.failing.add("tests.history");
  const view = await mount(h(App.Provider, { value: app }, h(TestsDock, null)));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "History").click());
  await until(() => view.root.textContent!.includes("The earlier runs could not be read"));
  host.failing.delete("tests.history");
  await settled(() => button(view.root, "History").click());
  await settled(() => button(view.root, "History").click());
  await until(() => !view.root.textContent!.includes("could not be read"));
});
