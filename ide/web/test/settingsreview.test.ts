// The Settings pages as a whole: whose settings each page holds, what a Watch
// device is told, words Search finds on the page, and screen reader mode as
// each device's own.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { General, screenReaderHint } from "../src/settings/General.tsx";
import { ProjectSettings } from "../src/settings/ProjectSettings.tsx";
import { KeptBy, readOnlyText } from "../src/settings/Settings.tsx";
import { pages } from "../src/settings/pages.tsx";
import { fakeDesk } from "./fakedesk.ts";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const words = (root: HTMLElement) => root.textContent!.replace(/\s+/g, " ");
const switchNamed = (root: HTMLElement, name: string) =>
  [...root.querySelectorAll<HTMLInputElement>('input[role="switch"]')].find((i) => i.parentElement!.textContent === name);

test("each page says whose settings it holds: this device's, or the host's, which a Watch device sees and cannot change", async (t) => {
  assert.deepEqual(pages.filter((p) => p.keptBy === "device").map((p) => p.id), ["notifications"]);
  const host = new FakeHost();
  host.role = "watch";
  const watcher = deskController(createClient(host.connect), memoryStorage());
  t.after(() => watcher.dispose());
  await until(() => watcher.state.conn.status === "connected");
  const hostPage = await mount(h(App.Provider, { value: watcher }, h(KeptBy, { keptBy: "host" })));
  t.after(() => hostPage.unmount());
  await settled();
  assert.equal(hostPage.root.querySelector(".banner")?.textContent, readOnlyText("build-01"));
  const devicePage = await mount(h(App.Provider, { value: watcher }, h(KeptBy, { keptBy: "device" })));
  t.after(() => devicePage.unmount());
  assert.match(words(devicePage.root), /Kept on this device\. Each device has its own\./);
  assert.equal(devicePage.root.querySelector(".banner"), null);

  // An Owner device is told nothing above the host's pages.
  const { app, done } = await fakeDesk();
  t.after(done);
  const owner = await mount(h(App.Provider, { value: app }, h(KeptBy, { keptBy: "host" })));
  t.after(() => owner.unmount());
  assert.equal(owner.root.textContent, "");
});

test("a page of settings says whether they are this project's or every project's", async (t) => {
  const { app, p, done } = await fakeDesk();
  t.after(done);
  await settled(() => app.switchProject(p.id));
  assert.deepEqual(pages.filter((x) => x.keptBy === "project").map((x) => x.id), ["project"]);
  assert.deepEqual(pages.filter((x) => x.allProjects).map((x) => x.id), ["general", "templates"]);
  const project = await mount(h(App.Provider, { value: app }, h(KeptBy, { keptBy: "project" })));
  t.after(() => project.unmount());
  assert.equal(words(project.root), `Kept for orchard on ${app.machine}, for every device. Other projects have their own.`);
  const every = await mount(h(App.Provider, { value: app }, h(KeptBy, { keptBy: "host", allProjects: true })));
  t.after(() => every.unmount());
  assert.equal(words(every.root), `Kept on ${app.machine} for every project, and the same on every device.`);
});

test("General shows every word Search finds for it, has no row that cannot change, and runs from common to rare", async (t) => {
  const { app, done } = await fakeDesk();
  t.after(done);
  const view = await mount(h(App.Provider, { value: app }, h(General, null)));
  t.after(() => view.unmount());
  await until(() => /Start Flockdeck when you sign in/.test(view.root.textContent!));
  const text = words(view.root);
  for (const term of pages.find((p) => p.id === "general")!.settings) assert.ok(text.includes(term), `Search finds "${term}" but General does not show it`);
  // A row with one value changes nothing.
  for (const gone of ["Theme", "Keymap", "Red Hat Mono"]) assert.ok(!text.includes(gone), gone);
  const headings = [...view.root.querySelectorAll("h3")].map((x) => x.textContent);
  assert.deepEqual(headings, ["Appearance", "Editor", "Terminal", "Keyboard shortcuts", "Layout", "Startup", "Sessions", "Local history", "TODO", "Debugging"]);
});

test("This project shows every word Search finds for it, and its switches say what they do", async (t) => {
  const { app, p, done } = await fakeDesk();
  t.after(done);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(ProjectSettings, null)));
  t.after(() => view.unmount());
  await until(() => /Model for new sessions/.test(view.root.textContent!));
  for (const term of pages.find((x) => x.id === "project")!.settings) assert.ok(words(view.root).includes(term), term);
  const ask = switchNamed(view.root, "Ask before a session starts a helper")!;
  assert.match(document.getElementById(ask.getAttribute("aria-describedby")!)!.textContent!, /starts its helpers without asking you/);
});

test("screen reader mode is this device's own: a Watch device turns it on, it is kept here, and the host is not asked", async (t) => {
  const host = new FakeHost();
  host.role = "watch";
  const storage = memoryStorage();
  const watcher = deskController(createClient(host.connect), storage);
  t.after(() => watcher.dispose());
  await until(() => watcher.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: watcher }, h(General, null)));
  t.after(() => view.unmount());
  await until(() => !!switchNamed(view.root, "Screen reader mode"));
  const reader = () => switchNamed(view.root, "Screen reader mode")!;
  assert.equal(reader().disabled, false, "a Watch device can change its own");
  assert.equal(document.getElementById(reader().getAttribute("aria-describedby")!)!.textContent, screenReaderHint);
  const sets = () => host.calls.filter((c) => c.method === "settings.set").length;
  await settled(() => reader().click());
  assert.equal(watcher.state.screenReader, true);
  assert.equal(sets(), 0);
  // The next window on this device starts with it on.
  const next = deskController(createClient(host.connect), storage);
  t.after(() => next.dispose());
  assert.equal(next.state.screenReader, true);
  await settled(() => reader().click());
  const third = deskController(createClient(host.connect), storage);
  t.after(() => third.dispose());
  assert.equal(third.state.screenReader, false);
});
