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
import { actionFor, type Key } from "../src/app/shortcuts.ts";
import { SessionBranch } from "../src/sessions/SessionTab.tsx";
import { QueueForm, QueuedLine } from "../src/sessions/Queue.tsx";
import { button, mount, settled, until } from "./dom.ts";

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

const press = (code: string, m: { alt?: boolean; meta?: boolean; shift?: boolean }): Key => ({
  code, key: "", altKey: !!m.alt, ctrlKey: false, metaKey: !!m.meta, shiftKey: !!m.shift,
});

test("Alt+Shift+J and K go through every session in the Sessions list's order, from a terminal too", async (t) => {
  assert.deepEqual(actionFor(press("KeyJ", { alt: true, shift: true }), "terminal", false), { type: "session", step: 1 });
  assert.deepEqual(actionFor(press("KeyK", { alt: true, shift: true }), "terminal", false), { type: "session", step: -1 });
  assert.deepEqual(actionFor(press("Digit9", { meta: true, alt: true }), "terminal", true), { type: "session", step: 1 });
  const host = new FakeHost();
  const a = host.addProject("orchard", "/work/orchard");
  const b = host.addProject("plum", "/work/plum");
  const docs = host.addSession(a.id, "Docs");
  const login = host.addSession(a.id, "Login", { pinned: true });
  const plum = host.addSession(b.id, "Plum");
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.sessions?.length === 3 && app.state.projects?.length === 2);
  const shown = () => {
    const tab = app.activeTab();
    return tab?.kind === "session" ? tab.sessionId : undefined;
  };
  const order: (string | undefined)[] = [];
  for (let i = 0; i < 4; i++) {
    app.nextSession(1);
    await until(() => shown() !== order.at(-1));
    order.push(shown());
  }
  assert.deepEqual(order, [login.id, docs.id, plum.id, login.id]);
  app.nextSession(-1);
  await until(() => shown() === plum.id);
});

test("what a session edited is listed newest first, each with its diff, in the session's folder", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a", "src/b.ts": "b" });
  host.worktrees.push({ path: "/work/login", branch: "fix-login" });
  const s = host.addSession(p.id, "Login", { checkout: "/work/login", filesTouched: ["a.txt", "src/b.ts", "/etc/hosts"] });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length);
  const view = await mount(h(App.Provider, { value: app }, h(SessionBranch, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".edited-files"));
  const list = [...view.root.querySelectorAll(".edited-files-list li span")].map((x) => x.textContent);
  assert.deepEqual(list, ["src/b.ts", "a.txt"]);
  assert.match(view.root.querySelector(".edited-files")!.textContent!, /and 1 file outside its folder/);
  const show = view.root.querySelectorAll<HTMLButtonElement>(".edited-files-list button")[0]!;
  await settled(() => show.click());
  await until(() => app.activeTab()?.kind === "diff");
  assert.deepEqual(app.activeTab(), { kind: "diff", path: "src/b.ts", checkout: "/work/login" });
});

test("a prompt queued on the desk is shown with Clear, which takes it away", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Login", { state: "working" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length);
  let done = 0;
  const form = await mount(h(App.Provider, { value: app }, h(QueueForm, { session: s, onDone: () => done++ })));
  t.after(() => form.unmount());
  const field = form.root.querySelector("textarea")!;
  await settled(() => {
    field.value = "then the docs\nand the notes";
    field.dispatchEvent(new InputEvent("input", { bubbles: true }));
  });
  await settled(() => button(form.root, "Queue").click());
  await until(() => done === 1);
  const queued = app.state.sessions!.find((x) => x.id === s.id)!;
  assert.equal(queued.queued, "then the docs\nand the notes");
  const line = await mount(h(App.Provider, { value: app }, h(QueuedLine, { session: queued })));
  t.after(() => line.unmount());
  assert.match(line.root.textContent!, /Sent when Claude waits:then the docs\nand the notes/);
  await settled(() => button(line.root, "Clear").click());
  await until(() => !app.state.sessions!.find((x) => x.id === s.id)!.queued);
  assert.deepEqual(host.calls.filter((c) => c.method === "sessions.queue").map((c) => c.params.text), ["then the docs\nand the notes", ""]);
});
