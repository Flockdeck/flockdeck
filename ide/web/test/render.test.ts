// Components drawn to HTML. Their stylesheets load as empty modules
// (scripts/css-stub.mjs), so this runs without a browser.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { render } from "preact-render-to-string";
import { Frame } from "../src/phone/app/PhoneShell.tsx";
import { createNav } from "../src/phone/app/nav.ts";
import { Controller, memoryStorage } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { ProjectsTab } from "../src/projects/ProjectsTab.tsx";

test("the phone's Back button is read as Back", () => {
  const nav = createNav();
  nav.set({ screen: { kind: "file", path: "a.txt" } });
  const html = render(h(Frame, { nav, title: "a.txt", children: null }));
  assert.match(html, /<span aria-hidden="true">‹<\/span> Back/);
});

test("Projects says why its buttons are off: not connected is not watch-only", async () => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  // Before the first answer the window is connecting, so read-only.
  const app = new Controller(createClient(host.connect), memoryStorage());
  app.store.set({ projects: host.projects });
  const html = render(h(App.Provider, { value: app }, h(ProjectsTab, {})));
  assert.match(html, /title="Not connected"/);
  assert.doesNotMatch(html, /can only watch/);
  app.dispose();
});
