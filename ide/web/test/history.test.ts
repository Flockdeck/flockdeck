// The local history: a file's versions beside the file now, restoring one,
// a folder's files with deleted ones, the places it opens from, the phone's
// file view, and its limits in the settings.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { tabId } from "../src/app/layout.ts";
import { tabMenu } from "../src/app/TabStrip.tsx";
import { FileHistory, FolderHistory } from "../src/history/HistoryTab.tsx";
import { General } from "../src/settings/General.tsx";
import { File as PhoneFile } from "../src/phone/files/File.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import type { Role } from "../../proto/ts/proto.ts";
import { button, mount, settled, window, isOff } from "./dom.ts";

async function rig(t: { after(f: () => unknown): void }, role: Role = "owner") {
  const host = new FakeHost();
  host.role = role;
  const project = host.addProject("orchard", "/work/orchard", { "a.txt": "now\n" });
  const yesterday = new Date(Date.now() - 24 * 3600 * 1000);
  host.keep(project.id, "a.txt", "first\n", { kind: "you" }, yesterday);
  host.keep(project.id, "a.txt", "second\n", { kind: "session", name: "Prunes" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  return { host, project, app };
}

const rows = (root: HTMLElement) => [...root.querySelectorAll<HTMLButtonElement>(".history-list button")];

/** The text of the compare side named name. */
const side = (root: HTMLElement, name: string) => root.querySelector(`[aria-label="${name}"]`)?.textContent ?? "";

async function until(f: () => boolean) {
  for (let i = 0; i < 100 && !f(); i++) await settled();
  assert.ok(f(), "waited in vain");
}

test("a file's versions are listed newest first, each beside the file now, and one is restored", { timeout: 20000 }, async (t) => {
  const { host, project, app } = await rig(t);
  const view = await mount(h(App.Provider, { value: app }, h(FileHistory, { tab: { kind: "history", path: "a.txt", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => rows(view.root).length === 2 && side(view.root, "The file now") !== "");
  const [newest, oldest] = rows(view.root);
  assert.match(newest!.textContent!, /Prunes/);
  assert.match(oldest!.textContent!, /You/);
  assert.match(oldest!.textContent!, /,/, "yesterday's version has no day");
  assert.ok(newest!.getAttribute("aria-pressed") === "true");
  assert.match(side(view.root, "The file now"), /now/);
  const named = () => view.root.querySelector<HTMLElement>("[aria-label^='Version of']");
  await until(() => /second/.test(named()?.textContent ?? ""));

  await settled(() => oldest!.click());
  await until(() => /first/.test(named()?.textContent ?? ""));

  await settled(() => button(view.root, "Restore this version").click());
  await until(() => rows(view.root).length === 4);
  assert.equal(host.files.get(project.id)!.get("a.txt")!.text, "first\n");
  // What the file held is kept, so the restore can be undone.
  assert.equal(host.history.get(project.id)!.at(-2)!.text, "now\n");
  assert.match(rows(view.root)[0]!.textContent!, /\(restored\)/);
  assert.match(app.state.toast?.text ?? "", /a\.txt is back to the version of/);
  // Undo puts back what the file held before the restore.
  const undo = app.state.toast!.action!;
  assert.equal(undo.label, "Undo");
  await settled(() => undo.run());
  await until(() => host.files.get(project.id)!.get("a.txt")!.text === "now\n");
  await until(() => app.state.toast?.text === "a.txt is back as it was before the restore.");
});

test("Undo of a restore leaves a file written to since as it is, and says so", { timeout: 20000 }, async (t) => {
  const { host, project, app } = await rig(t);
  const view = await mount(h(App.Provider, { value: app }, h(FileHistory, { tab: { kind: "history", path: "a.txt", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => rows(view.root).length === 2);
  await settled(() => button(view.root, "Restore this version").click());
  await until(() => !!app.state.toast?.action);
  const undo = app.state.toast!.action!;
  host.touch(project.id, "a.txt", "a session wrote this\n");
  await settled(() => undo.run());
  await until(() => !/^a\.txt is back to/.test(app.state.toast?.text ?? ""));
  assert.equal(host.files.get(project.id)!.get("a.txt")!.text, "a session wrote this\n");
  assert.match(app.state.toast?.text ?? "", /changed since/i);
});

test("a file's history reads again for a change to that file on disk, not for a change to another", { timeout: 20000 }, async (t) => {
  const { host, project, app } = await rig(t);
  const view = await mount(h(App.Provider, { value: app }, h(FileHistory, { tab: { kind: "history", path: "a.txt", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => rows(view.root).length === 2);
  const reads = () => host.calls.filter((c) => c.method === "history.list").length;
  const before = reads();
  for (let i = 0; i < 20; i++) host.touch(project.id, `other${i}.txt`, "x\n");
  await new Promise((r) => setTimeout(r, 300));
  await settled();
  assert.equal(reads(), before, "20 changes to other files read nothing");
  host.keep(project.id, "a.txt", "third\n");
  host.touch(project.id, "a.txt", "third\n");
  await until(() => rows(view.root).length === 3);
});

test("a device that can only watch sees the history and is offered no Restore", { timeout: 20000 }, async (t) => {
  const { app } = await rig(t, "watch");
  const view = await mount(h(App.Provider, { value: app }, h(FileHistory, { tab: { kind: "history", path: "a.txt", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => rows(view.root).length === 2);
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "Restore this version"));
});

test("a folder's history lists deleted files, and each opens its own history", { timeout: 20000 }, async (t) => {
  const { host, project, app } = await rig(t);
  host.keep(project.id, "src/gone.txt", "was here\n");
  const view = await mount(h(App.Provider, { value: app }, h(FolderHistory, { tab: { kind: "folderHistory", path: "src", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => rows(view.root).length === 1);
  assert.match(rows(view.root)[0]!.textContent!, /src\/gone\.txt \(deleted\).*1 version/);
  await settled(() => rows(view.root)[0]!.click());
  const want = tabId({ kind: "history", path: "src/gone.txt", checkout: "" });
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => tabId(x) === want)), "the file's history did not open");
});

test("a file's tab menu opens its history, and the settings hold its limits", { timeout: 20000 }, async (t) => {
  const { host, app } = await rig(t);
  const tab = { kind: "file" as const, path: "a.txt", checkout: "" };
  const item = tabMenu(app, tab, [tab]).find((m) => m.label === "Local history");
  assert.ok(item, "no Local history in the tab menu");
  item.run();
  assert.equal(tabId(app.state.layout.groups[app.state.layout.focused]!.tabs.at(-1)!), tabId({ kind: "history", path: "a.txt", checkout: "" }));

  const view = await mount(h(App.Provider, { value: app }, h(General, null)));
  t.after(() => view.unmount());
  const label = [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Keep versions for");
  const field = document.getElementById(label!.htmlFor) as HTMLSelectElement;
  assert.equal(field.value, "30");
  field.value = "7";
  await settled(() => field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event));
  await until(() => host.settings.history.keepDays === 7);
  assert.equal(host.settings.history.maxMB, 256);
});

test("the phone's file view shows the local history and the git history, and Back walks out, the focus going with it", { timeout: 20000 }, async (t) => {
  const { host, app } = await rig(t);
  const change = { id: "2".repeat(40), parents: [], author: "Ada", email: "ada@example.com", date: "2026-03-02T10:00:00Z", subject: "Change 2" };
  host.commits = [change];
  host.commitFiles.set(change.id, [{ path: "a.txt", status: "M" }]);
  const opened: string[] = [];
  const view = await mount(h(App.Provider, { value: app }, h(PhoneFile, { path: "a.txt", onOpenFile: (path: string) => void opened.push(path) })));
  t.after(() => view.unmount());
  const text = () => view.root.textContent ?? "";

  // Each screen replaces the button that opened it, so the focus goes to Back at the top, and Back gives it to the opener again.
  const focused = () => (document.activeElement as HTMLElement).textContent;
  await until(() => text().includes("Local history"));
  button(view.root, "Local history").focus();
  await settled(() => button(view.root, "Local history").click());
  await until(() => rows(view.root).length === 2);
  assert.ok(focused() === "Back to the file", focused()!);
  assert.equal(isOff(button(view.root, "Restore this version")), false);
  await settled(() => button(view.root, "Back to the file").click());
  await until(() => text().includes("Git history"));
  assert.ok(focused() === "Local history", focused()!);

  button(view.root, "Git history").focus();
  await settled(() => button(view.root, "Git history").click());
  await until(() => text().includes("Commits that changed a.txt"));
  await settled(() => button(view.root, "Change 2").click());
  // The commit opens on the phone's stack, not as a desk tab.
  await until(() => !!view.root.querySelector("[aria-label='Show diff of a.txt']"));
  assert.ok(focused() === "Back", focused()!);
  assert.ok(!app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "commit")), "a desk tab opened");
  await settled(() => button(view.root, "Back").click());
  await until(() => text().includes("Commits that changed a.txt"));
  await settled(() => button(view.root, "Back to the file").click());
  await until(() => text().includes("Local history"));
  assert.ok(focused() === "Git history", focused()!);
  assert.deepEqual(opened, []);
});
