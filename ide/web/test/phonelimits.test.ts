// The phone brought up to the desk when Claude's usage runs out: a limited
// session needs you in the list and says until when, its screen offers to
// continue it locally or wait, the way back once the limit resets, and the
// warning before starting on Anthropic.
import { button, mount, settled, until, window } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { Provider, Session } from "../../proto/ts/proto.ts";
import { App } from "../src/app/ctx.ts";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { clock } from "../src/app/time.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { PhoneShell } from "../src/phone/app/PhoneShell.tsx";
import { Roster } from "../src/phone/sessions/Roster.tsx";
import { Start } from "../src/phone/start/Start.tsx";

const local: Provider = { id: "loc", name: "Local", kind: "ollama", model: "qwen3:30b", port: 11435 };
// Later today, so the line says the time alone.
const resets = new Date(new Date().setHours(23, 0, 0, 0));
const resetsAt = Math.floor(resets.getTime() / 1000);

/** A phone on a host with project orchard and one session, which is out of Claude usage unless extra says. */
async function phone(t: { after(f: () => unknown): void }, extra: Partial<Session> = {}, providers: Provider[] = [local]) {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  host.providers = providers;
  const s = host.addSession(p.id, "Fix the form", { provider: "anthropic", state: "limited", limit: { reason: "rate_limit", resetsAt }, ...extra });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.conn.status === "connected" && !!app.state.sessions && !!app.state.projectId);
  return { host, app, p, s };
}

const text = (root: HTMLElement) => root.textContent ?? "";

test("a session out of Claude usage needs you in the phone's list, with until when", { timeout: 20000 }, async (t) => {
  const { app } = await phone(t);
  const view = await mount(h(App.Provider, { value: app }, h(Roster, { onOpen: () => {}, onBranch: () => {}, onStart: () => {}, onTeam: () => {} })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("section"));
  const needs = view.root.querySelector<HTMLElement>('section[aria-label="Needs you"]');
  assert.ok(needs, "in Needs you");
  assert.match(text(needs), new RegExp(`out of Claude usage until ${clock(resets)}`));
});

test("a limited session's screen on the phone continues it on the provider, or waits", { timeout: 20000 }, async (t) => {
  const { host, app, s } = await phone(t);
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  await until(() => text(view.root).includes("Fix the form"));
  await settled(() => view.root.querySelector<HTMLButtonElement>(`[data-focus-key="${s.id}"]`)!.click());
  await until(() => text(view.root).includes("Continue on Local"));
  assert.ok(text(view.root).includes(`out of Claude usage until ${clock(resets)}`));
  assert.ok(text(view.root).includes(`Claude's usage limit is reached until ${clock(resets)}`));

  await settled(() => button(view.root, "Wait").click());
  assert.ok(!text(view.root).includes("Continue on Local"), "Wait puts the notice away");
  assert.ok(!host.calls.some((c) => c.method === "sessions.moveTo"), "nothing moves unasked");
});

test("Continue on the phone moves the session, and with no provider the phone goes to More's Add field", { timeout: 20000 }, async (t) => {
  await t.test("with a provider", async (t) => {
    const { host, app, s } = await phone(t);
    const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
    t.after(() => view.unmount());
    await until(() => !!view.root.querySelector(`[data-focus-key="${s.id}"]`));
    await settled(() => view.root.querySelector<HTMLButtonElement>(`[data-focus-key="${s.id}"]`)!.click());
    await until(() => text(view.root).includes("Continue on Local"));
    await settled(() => button(view.root, "Continue on Local").click());
    await until(() => host.calls.some((c) => c.method === "sessions.moveTo"));
    assert.deepEqual(host.calls.find((c) => c.method === "sessions.moveTo")!.params, { id: s.id, provider: "loc" });
  });
  await t.test("with none", async (t) => {
    const { app, s } = await phone(t, {}, []);
    const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
    t.after(() => view.unmount());
    await until(() => !!view.root.querySelector(`[data-focus-key="${s.id}"]`));
    await settled(() => view.root.querySelector<HTMLButtonElement>(`[data-focus-key="${s.id}"]`)!.click());
    await until(() => text(view.root).includes("Add a provider in More"));
    await settled(() => {
      const add = button(view.root, "Add a provider");
      add.focus();
      add.click();
    });
    await until(() => text(view.root).includes("Providers"));
    assert.ok(view.root.querySelector('.phone-tabs [aria-current="page"]')!.textContent!.startsWith("More"));
    // The field a provider is added from takes the focus, not the tab's heading.
    const field = () => {
      const label = [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Add");
      return label && view.root.querySelector(`[id="${label.getAttribute("for")}"]`);
    };
    await until(() => !!field() && (window.document.activeElement as unknown as Element) === field());
    await settled();
    assert.ok((window.document.activeElement as unknown as Element) === field(), "it keeps the focus after the tab changes");
  });
});

test("once the limit resets, the phone's list offers to move the sessions back to Anthropic", { timeout: 20000 }, async (t) => {
  // Between turns, since one at work is offered only once its turn ends.
  const { host, app, s } = await phone(t, { provider: "loc", state: "idle", limit: undefined, movedFrom: "anthropic" });
  host.limits = { limited: true };
  const view = await mount(h(App.Provider, { value: app }, h(Roster, { onOpen: () => {}, onBranch: () => {}, onStart: () => {}, onTeam: () => {} })));
  t.after(() => view.unmount());
  // Until it ends, the notice asks the person to say when it has.
  await until(() => text(view.root).includes("Claude's usage is back"));
  assert.ok(!text(view.root).includes("used again"), "not while it has not");
  await settled(() => host.setLimits({ limited: false }));
  await until(() => text(view.root).includes("Claude can be used again"));
  await settled(() => button(view.root, "Move 1 session back").click());
  await until(() => host.calls.some((c) => c.method === "sessions.moveTo"));
  assert.deepEqual(host.calls.find((c) => c.method === "sessions.moveTo")!.params, { id: s.id, provider: "anthropic" });
});

test("the phone's Start warns before a session on Anthropic while it has run out, and not on another provider", { timeout: 20000 }, async (t) => {
  const { host, app } = await phone(t, { state: "idle", limit: undefined });
  host.limits = { limited: true, reason: "rate_limit", resetsAt };
  const view = await mount(h(App.Provider, { value: app }, h(Start, { onStarted: () => {} })));
  t.after(() => view.unmount());
  await until(() => text(view.root).includes("A session on Anthropic would stop at its first prompt"));
  assert.ok(text(view.root).includes("Choose another provider under Options"));
  const provider = [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Provider")!;
  const select = view.root.querySelector<HTMLSelectElement>(`[id="${provider.getAttribute("for")}"]`)!;
  await settled(() => {
    select.value = "loc";
    select.dispatchEvent(new Event("input", { bubbles: true }));
  });
  assert.ok(!text(view.root).includes("would stop at its first prompt"));
});

test("a lead's screen on the phone names a helper waiting for the person and opens it", { timeout: 20000 }, async (t) => {
  const { host, app, p, s } = await phone(t, { state: "idle", provider: undefined, limit: undefined });
  const web = host.addSession(p.id, "web", { parentId: s.id, state: "waiting", waitingFor: "permission", tool: "Bash" });
  host.emit("session.changed", web);
  await until(() => app.state.sessions?.length === 2);
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  await until(() => text(view.root).includes("Fix the form"));
  await settled(() => view.root.querySelector<HTMLButtonElement>(`[data-focus-key="${s.id}"]`)!.click());
  await until(() => text(view.root).includes("1 helper running: web waiting: Bash, which only you can answer"));
  await settled(() => button(view.root, "Open web").click());
  await until(() => !text(view.root).includes("1 helper running"));
  assert.match(text(view.root), /‹ Backweb/, "web's own screen");
});
