// Screen reader names and read-outs found missing in the keyboard and
// screen reader pass: searches and filters say what they found, and each
// terminal's input is named by what it belongs to.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { SettingsTab, searchText } from "../src/settings/Settings.tsx";
import { SessionsTool, foundText, shownText } from "../src/sessions/Sessions.tsx";
import { inputName } from "../src/term/Terminal.tsx";
import { MergeCard, mergeStateText } from "../src/review/merge/MergeCard.tsx";
import { ruleOf } from "./webfiles.ts";
import { mount, settled, until, window } from "./dom.ts";

const type = (field: HTMLInputElement, text: string) =>
  settled(() => {
    field.value = text;
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });

test("a settings search says how many pages and settings it found, from a region there before it", { timeout: 20000 }, async (t) => {
  assert.equal(searchText("zzzz ", []), 'No settings match "zzzz".');
  assert.equal(searchText("reset", [{ matched: ["Reset layout"] }]), "1 page, 1 setting. Enter opens the first.");
  assert.equal(searchText("general", [{ matched: [] }]), "1 page. Enter opens the first.");
  const app = deskController(createClient(new FakeHost().connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(SettingsTab, {})));
  t.after(() => view.unmount());
  const region = view.root.querySelector('.settings-side [role="status"]')!;
  assert.equal(region.textContent, "");
  await type(view.root.querySelector<HTMLInputElement>('input[aria-label="Search settings"]')!, "reset layout");
  assert.ok(view.root.querySelector('.settings-side [role="status"]') === region, "the same region, there before");
  assert.equal(region.textContent, "1 page, 1 setting. Enter opens the first.");
});

test("filtering the sessions says how many are left, and a conversation search what it found", { timeout: 20000 }, async (t) => {
  assert.equal(shownText(0), "No sessions match.");
  assert.equal(shownText(2), "2 sessions shown.");
  assert.equal(foundText({ result: undefined, error: undefined } as never), "");
  assert.equal(foundText({ result: { matches: [] }, error: undefined } as never), "No conversation says that.");
  assert.equal(foundText({ result: { matches: [{}, {}, {}] }, error: undefined } as never), "3 conversations found.");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  for (const name of ["Fix login", "Docs", "Tests", "Lint", "Release", "Search"]) host.addSession(p.id, name);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) >= 6);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  const label = () => [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Filter sessions");
  await until(() => !!label());
  const field = window.document.getElementById(label()!.getAttribute("for")!) as unknown as HTMLInputElement;
  const region = () => view.root.querySelector('.session-filter [role="status"]')!;
  assert.equal(region().textContent, "");
  await type(field!, "fix");
  assert.equal(region().textContent, "1 session shown.");
  await type(field!, "nothing like it");
  assert.equal(region().textContent, "No sessions match.");
});

test("a terminal's input is named by what it is the terminal of", () => {
  assert.equal(inputName("Fix login"), "Fix login, terminal input");
  assert.equal(inputName(undefined), "Terminal input");
});

test("a merge card reads out why it is blocked, or that it would conflict, from a region there before", { timeout: 20000 }, async (t) => {
  assert.equal(mergeStateText(undefined, undefined), "");
  assert.equal(mergeStateText("checks are running", undefined), "Blocked: checks are running");
  assert.equal(mergeStateText("checks are running", "Merging would conflict in 1 file"), "Blocked: checks are running. Merging would conflict in 1 file");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(MergeCard, { checkout: "/work/orchard-wt/side" })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector('.merge-card [role="status"]'));
  const region = view.root.querySelector('.merge-card [role="status"]')!;
  assert.equal(region.textContent, "");
  host.merge = { ...host.merge, blocked: "checks are running" };
  host.emit("vcs.changed", { projectId: p.id, checkout: "/work/orchard-wt/side" });
  await until(() => region.textContent === "Blocked: checks are running");
});

test("the focus ring is white on every selected fill, where blue would not stand out", () => {
  for (const selector of [".tree-row.is-selected:focus-visible", ".change.is-selected:focus-visible", ".command-row.is-selected:focus-visible", ".debug-frames button.on:focus-visible", '.settings-nav button[aria-current="page"]:focus-visible', ".diff-num.is-picked:focus-visible"])
    assert.match(ruleOf("src/styles/base.css", selector), /outline-color: var\(--tx-hi\)/, selector);
});
