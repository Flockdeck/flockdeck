import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { HostError } from "../src/net/transport.ts";
import type { Provider } from "../../proto/ts/proto.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { SessionTab } from "../src/sessions/SessionTab.tsx";
import { SessionsTool } from "../src/sessions/Sessions.tsx";
import { NewSession } from "../src/sessions/new/NewSession.tsx";
import { SettingsTab } from "../src/settings/Settings.tsx";
import { dot, filterOf, stateLine } from "../src/sessions/model.ts";
import { continueChoices } from "../src/limits/model.ts";
import { resetText } from "../src/limits/text.ts";
import { limitTitle } from "../src/limits/words.ts";
import { clock, day } from "../src/app/time.ts";
import { deskController } from "./deskapp.ts";
import { said } from "../src/app/spoken.ts";
import { fakeDesk } from "./fakedesk.ts";
import { button, isOff, mount, settled, until } from "./dom.ts";

const local: Provider = { id: "loc", name: "Local", kind: "ollama", model: "qwen3:30b", port: 11435 };
const service: Provider = { id: "svc", name: "Service", kind: "custom", baseUrl: "http://127.0.0.1:8080", model: "glm" };

/** A desk on a fake host of minor, the newest when left out, whose one project has one session, with no terminal so none is drawn. */
async function desk(t: { after(f: () => void): void }, session: Parameters<FakeHost["addSession"]>[2], minor?: number) {
  const host = new FakeHost();
  if (minor !== undefined) host.minor = minor;
  const p = host.addProject("orchard", "/o");
  host.providers = [local, service];
  const s = host.addSession(p.id, "Fix the form", { termId: undefined, provider: "anthropic", ...session });
  const client = createClient(host.connect);
  const app = deskController(client, memoryStorage());
  t.after(() => (app.dispose(), client.close()));
  await until(() => app.state.sessions !== undefined);
  app.store.set({ projectId: p.id });
  return { host, app, p, s };
}

test("a limit says what ran out and until when, on the day it resets when that is not today", () => {
  const now = new Date(2026, 11, 14, 15, 0);
  const today = new Date(2026, 11, 14, 18, 0).getTime() / 1000;
  const tuesday = new Date(2026, 11, 16, 9, 30).getTime() / 1000;
  assert.equal(limitTitle({ reason: "rate_limit", resetsAt: today }, now), `Claude's usage limit is reached until ${clock(new Date(today * 1000))}`);
  assert.equal(resetText(tuesday, now), `${day(new Date(tuesday * 1000))} ${clock(new Date(tuesday * 1000))}`);
  assert.equal(limitTitle({ reason: "billing" }, now), "Claude's credit has run out");
  assert.equal(limitTitle({ reason: "usage" }, now), "Claude's usage limit is reached");
});

test("a limited session waits for the person: its dot, its line and its filter say so", () => {
  const s = { id: "a", state: "limited", limit: { reason: "rate_limit" } } as Parameters<typeof dot>[0];
  assert.equal(dot(s), "waiting");
  assert.equal(stateLine(s), "out of Claude usage");
  assert.equal(filterOf(s), "waiting");
});

test("a session continues on its project's provider when that is another, else on the first local one", () => {
  const anthropic: Provider = { id: "anthropic", name: "Anthropic", kind: "anthropic" };
  assert.deepEqual(continueChoices([anthropic, service, local], "svc"), { list: [service, local], first: "svc" });
  assert.equal(continueChoices([anthropic, service, local], undefined).first, "loc");
  assert.equal(continueChoices([anthropic, service], undefined).first, "svc");
  assert.equal(continueChoices([anthropic], undefined).first, undefined);
});

test("a session that ran out asks before it moves: Continue on the provider picked resumes it there, Wait leaves it", async (t) => {
  const { host, app, s } = await desk(t, { state: "limited", limit: { reason: "rate_limit" } });
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Claude's usage limit is reached"));
  assert.ok(!host.calls.some((c) => c.method === "sessions.moveTo"), "nothing moves unasked");

  await settled(() => button(view.root, "Wait").click());
  await until(() => !view.root.textContent!.includes("Claude's usage limit is reached"));
  assert.ok(!host.calls.some((c) => c.method === "sessions.moveTo"));
  view.unmount();

  const again = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  t.after(() => again.unmount());
  await until(() => again.root.textContent!.includes("Continue on Local"));
  // The button names the provider picked, a service as well as a local one.
  const pick = (id: string) =>
    settled(() => {
      const label = [...again.root.querySelectorAll("label")].find((l) => l.textContent === "Continue on")!;
      const field = again.root.querySelector<HTMLSelectElement>(`[id="${label.getAttribute("for")}"]`)!;
      field.value = id;
      field.dispatchEvent(new Event("input", { bubbles: true }));
    });
  await pick("svc");
  assert.ok(button(again.root, "Continue on Service"));
  await pick("loc");
  await settled(() => button(again.root, "Continue on Local").click());
  await until(() => host.calls.some((c) => c.method === "sessions.moveTo"));
  assert.deepEqual(host.calls.find((c) => c.method === "sessions.moveTo")!.params, { id: s.id, provider: "loc" });
  await until(() => host.sessions[0]!.provider === "loc" && host.sessions[0]!.movedFrom === "anthropic");
});

test("a local model not downloaded is got from the limit's notice, with its progress, and the session continues once it is ready", async (t) => {
  const { host, app, s } = await desk(t, { state: "limited", limit: { reason: "rate_limit" } });
  host.setProviderStatus({ id: local.id, state: "refused", code: "model_missing", reason: "the model is not downloaded" });
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Continue on Local"));
  await until(() => view.root.textContent!.includes("Local: Not running: the model is not downloaded"));
  assert.ok(isOff(button(view.root, "Continue on Local")), "it cannot start before the model is there");
  await settled(() => button(view.root, "Download model").click());
  await until(() => host.calls.some((c) => c.method === "providers.pull"));
  host.setProviderStatus({ id: local.id, state: "downloading", completed: 2e9, total: 18e9 });
  await until(() => /Local: Downloading the model/.test(view.root.textContent!) && /: \S+ \S+ of \S+ \S+/.test(view.root.textContent!));
  assert.ok(isOff(button(view.root, "Continue on Local")));
  host.setProviderStatus({ id: local.id, state: "stopped" });
  await until(() => !isOff(button(view.root, "Continue on Local")));
  assert.equal([...view.root.querySelectorAll("button")].some((b) => b.textContent === "Download model"), false, "nothing is left to download");
  await settled(() => button(view.root, "Continue on Local").click());
  await until(() => host.sessions[0]!.provider === "loc");
});

test("once the limit resets, the sessions that moved off Anthropic are offered the way back", async (t) => {
  const { host, app } = await desk(t, { provider: "loc", movedFrom: "anthropic", state: "idle" });
  host.limits = { limited: true, reason: "usage", resetsAt: Math.floor(Date.now() / 1000) + 3600 };
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => host.calls.some((c) => c.method === "limits.get"));
  await settled();
  assert.ok(!view.root.textContent!.includes("used again"), "not while it is still limited");

  await settled(() => host.setLimits({ limited: false }));
  await until(() => view.root.textContent!.includes("Claude can be used again"));
  await settled(() => button(view.root, "Move 1 session back").click());
  await until(() => host.sessions[0]!.provider === "anthropic");
  assert.equal(host.sessions[0]!.movedFrom, undefined);
  await until(() => !view.root.textContent!.includes("used again"));
});

test("New session warns before starting on Anthropic while it has run out, and not on another provider", async (t) => {
  const { host, app, p, done } = await fakeDesk();
  t.after(done);
  host.providers = [service];
  // The window read the list as it connected; it reads the one set here.
  await app.readProviders();
  host.limits = { limited: true, reason: "rate_limit" };
  app.store.set({ projects: host.projects, projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("A session on Anthropic would stop at its first prompt"));
  const select = [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Provider")!;
  const field = view.root.querySelector<HTMLSelectElement>(`[id="${select.getAttribute("for")}"]`)!;
  await settled(() => {
    field.value = "svc";
    field.dispatchEvent(new Event("input", { bubbles: true }));
  });
  assert.ok(!view.root.textContent!.includes("would stop at its first prompt"));
});

test("a session that runs out is told on the desktop with its reset time and the provider to continue on, and several together in one notice", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const a = host.addSession(p.id, "Fix the form", { state: "working" });
  const b = host.addSession(p.id, "Write the docs", { state: "working" });
  host.providers = [{ id: "svc", name: "OpenRouter", kind: "custom", baseUrl: "https://openrouter.ai/api", model: "qwen3-coder" }];
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => (app.state.providers?.providers.length ?? 0) === 2);
  let shown = 0;
  app.notifier = { permission: () => "granted", ask: async () => "granted", show: () => (shown++, true) };
  app.setNotify({ browser: true });
  await until(() => (app.state.sessions?.length ?? 0) === 2);
  const resets = new Date();
  resets.setHours(23, 59, 0, 0);
  host.setSession(a.id, { state: "limited", limit: { reason: "rate_limit", resetsAt: Math.floor(resets.getTime() / 1000) } });
  await until(() => app.state.toast !== undefined);
  assert.equal(app.state.toast!.text, `Fix the form is out of Claude usage until ${clock(resets)}: continue it on OpenRouter or wait`, "it names the provider its notice offers, which need not be local");
  assert.equal(app.state.toast!.review, undefined);
  assert.equal(shown, 1);
  host.setSession(b.id, { state: "limited", limit: { reason: "rate_limit" } });
  await until(() => app.state.toast!.text.startsWith("2 sessions"));
  assert.equal(app.state.toast!.text, "2 sessions are out of Claude usage: Fix the form and Write the docs");
});

test("Move back moves a session at its prompt at once, and one in a turn once the turn ends", async (t) => {
  const { host, app, p } = await desk(t, { provider: "loc", movedFrom: "anthropic", state: "idle" });
  const working = host.addSession(p.id, "Add the tests", { termId: undefined, provider: "loc", movedFrom: "anthropic", state: "working" });
  await app.loadSessions();
  host.limits = { limited: false };
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Claude can be used again"));
  assert.ok(view.root.textContent!.includes("Add the tests is in the middle of a turn, so it moves once it ends."));
  await settled(() => button(view.root, "Move 2 sessions back").click());
  await until(() => host.sessions[0]!.provider === "anthropic");
  const asked = host.calls.filter((c) => c.method === "sessions.moveTo").map((c) => c.params);
  assert.deepEqual(asked, [{ id: host.sessions[0]!.id, provider: "anthropic" }, { id: working.id, provider: "anthropic", afterTurn: true }]);
  assert.ok(host.sessions[1]!.provider === "loc" && host.sessions[1]!.movingTo === "anthropic", "the session at work waits for its turn");
  await until(() => said.get().text === "Fix the form is back on Anthropic. Add the tests is in the middle of a turn, so it moves once it ends.");
  await until(() => !view.root.textContent!.includes("Claude can be used again"));

  await settled(() => host.setSession(working.id, { state: "idle" }));
  await until(() => host.sessions[1]!.provider === "anthropic");
  assert.equal(host.sessions[1]!.movingTo, undefined);
});

test("an older host's Move back leaves a session in a turn and offers it once the turn ends", async (t) => {
  const { host, app, p } = await desk(t, { provider: "loc", movedFrom: "anthropic", state: "idle" }, 23);
  const working = host.addSession(p.id, "Add the tests", { termId: undefined, provider: "loc", movedFrom: "anthropic", state: "working" });
  await app.loadSessions();
  host.limits = { limited: false };
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Claude can be used again"));
  assert.ok(view.root.textContent!.includes("Add the tests is offered once its turn ends."));
  await settled(() => button(view.root, "Move 1 session back").click());
  await until(() => host.sessions[0]!.provider === "anthropic");
  assert.ok(host.sessions[1]!.provider === "loc", "the session at work was moved");

  await settled(() => host.setSession(working.id, { state: "idle" }));
  await until(() => view.root.textContent!.includes("Claude can be used again"));
  await settled(() => button(view.root, "Move 1 session back").click());
  await until(() => host.sessions[1]!.provider === "anthropic");
});

test("a session waiting to move says so, and Move now asks before it cuts the turn short", async (t) => {
  const { host, app, s } = await desk(t, { provider: "loc", movedFrom: "anthropic", state: "working", movingTo: "anthropic" });
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Waiting to move to Anthropic"));
  assert.ok(view.root.textContent!.includes("It moves once its turn ends, so the turn is not cut short."));
  assert.equal(stateLine(app.state.sessions!.find((x) => x.id === s.id)!), "working, moves once the turn ends", "its row says so too");
  await settled(() => button(view.root, "Move now...").click());
  const dialog = app.state.dialog;
  assert.ok(dialog?.kind === "confirm" && dialog.danger);
  assert.ok(dialog.text.includes("Its turn stops part way"));
  assert.ok(!host.calls.some((c) => c.method === "sessions.moveTo"), "nothing moves before it is confirmed");
  await dialog.run();
  assert.deepEqual(host.calls.find((c) => c.method === "sessions.moveTo")!.params, { id: s.id, provider: "anthropic" });
  await until(() => !view.root.textContent!.includes("Waiting to move"));
});


test("moving back tries every session, and a refusal names the session it was for", async (t) => {
  const { host, app, p } = await desk(t, { provider: "loc", movedFrom: "anthropic", state: "idle" });
  host.addSession(p.id, "Add the tests", { termId: undefined, provider: "loc", movedFrom: "anthropic", state: "idle" });
  await app.loadSessions();
  host.limits = { limited: false };
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Claude can be used again"));
  host.failing.add("sessions.moveTo");
  await settled(() => button(view.root, "Move 2 sessions back").click());
  await until(() => view.root.textContent!.includes("Add the tests was not moved back"));
  assert.equal(host.calls.filter((c) => c.method === "sessions.moveTo").length, 2, "the second is tried after the first is refused");
  assert.ok(view.root.textContent!.includes("Fix the form was not moved back. The machine is busy."));
});

test("Wait says when the usage resets and what to do then, and the choice can be had again", async (t) => {
  const resetsAt = Math.floor(Date.now() / 1000) + 3600;
  const { app, s } = await desk(t, { state: "limited", limit: { reason: "rate_limit", resetsAt } });
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Continue on Local"));
  await settled(() => button(view.root, "Wait").click());
  assert.match(view.root.textContent!, new RegExp(`Waiting for Claude's usage to reset at ${resetText(resetsAt)}\\. Send the session a message then to carry on\\.`));
  await settled(() => button(view.root, "Continue elsewhere instead").click());
  assert.ok(button(view.root, "Continue on Local"));
});

test("a move a computer short of memory refuses asks, and Start anyway moves it", async (t) => {
  const { host, app, s } = await desk(t, { state: "limited", limit: { reason: "rate_limit" } });
  host.lowMemory = "This machine has 1.0 GB free. Each Claude Code session uses about 400 MB.";
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Continue on Local"));
  await settled(() => button(view.root, "Continue on Local").click());
  await until(() => app.state.dialog?.kind === "confirm");
  const asked = app.state.dialog as { title: string; action: string; run: () => Promise<void> };
  assert.deepEqual([asked.title, asked.action], ["Memory is low", "Start anyway"]);
  assert.equal(host.sessions[0]!.provider, "anthropic", "nothing moved before the answer");
  await settled(() => asked.run());
  assert.deepEqual(host.calls.filter((c) => c.method === "sessions.moveTo").at(-1)!.params, { id: s.id, provider: "loc", startAnyway: true });
  await until(() => host.sessions[0]!.provider === "loc");
});

test("a move refused because Ollama is not installed links to where to get it", async (t) => {
  const { app, s } = await desk(t, { state: "limited", limit: { reason: "rate_limit" } });
  const said = "Ollama is not installed on this machine. Get it from ollama.com, then move the session again.";
  const call = app.transport.call.bind(app.transport);
  app.transport.call = (async (method: string, params: unknown) => {
    if (method === "sessions.moveTo") throw new HostError("unavailable", said);
    return call(method as never, params as never);
  }) as typeof app.transport.call;
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Continue on Local"));
  await settled(() => button(view.root, "Continue on Local").click());
  await until(() => !!view.root.querySelector(".field-error"));
  const error = view.root.querySelector(".field-error")!;
  assert.equal(error.textContent, said.replace(/\.$/, ""), "the words are as the host said them");
  const link = error.querySelector("a")!;
  assert.deepEqual([link.textContent, link.getAttribute("href"), link.getAttribute("target"), link.getAttribute("rel")], ["ollama.com", "https://ollama.com", "_blank", "noreferrer"]);
});

test("with no provider but Anthropic, the notice of a session that ran out says to add one, not to continue locally", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const a = host.addSession(p.id, "Fix the form", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => app.state.providers !== undefined && (app.state.sessions?.length ?? 0) === 1);
  host.setSession(a.id, { state: "limited", limit: { reason: "rate_limit" } });
  await until(() => app.state.toast !== undefined);
  assert.equal(app.state.toast!.text, "Fix the form is out of Claude usage: add another provider to continue it meanwhile, or wait");
});

/** Clicks b with the focus on it, as a person does. */
const press = (b: HTMLElement) => settled(() => (b.focus(), b.click()));
/** Whether the focus is on a control still on the page and outside every notice. */
const focusLeftNotice = () => {
  const at = document.activeElement;
  return at instanceof HTMLElement && at !== document.body && at.isConnected && !at.closest(".banner");
};

test("Wait and its way back each put the focus on the first control of what replaces them", async (t) => {
  const { app, s } = await desk(t, { state: "limited", limit: { reason: "rate_limit" } });
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Continue on Local"));
  await press(button(view.root, "Wait"));
  assert.ok(document.activeElement === button(view.root, "Continue elsewhere instead"));
  await press(button(view.root, "Continue elsewhere instead"));
  assert.ok(document.activeElement === button(view.root, "Continue on Local"));
});

test("once a session moves, its notice goes with the focus left near it, and a screen reader is told where it went", async (t) => {
  const { host, app, s } = await desk(t, { state: "limited", limit: { reason: "rate_limit" } });
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Continue on Local"));
  await press(button(view.root, "Continue on Local"));
  await until(() => host.sessions[0]!.provider === "loc" && !view.root.querySelector(".banner"));
  await until(focusLeftNotice);
  await until(() => said.get().text === "Fix the form continues on Local");
});

test("moving back, or Not now, leaves the focus near the notice that goes, and moving back is told", async (t) => {
  const { host, app } = await desk(t, { provider: "loc", movedFrom: "anthropic", state: "idle" });
  host.limits = { limited: false };
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Claude can be used again"));
  await press(button(view.root, "Not now"));
  assert.ok(!view.root.textContent!.includes("used again"));
  await until(focusLeftNotice);
  view.unmount();

  const again = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => again.unmount());
  await until(() => again.root.textContent!.includes("Claude can be used again"));
  await press(button(again.root, "Move 1 session back"));
  await until(() => host.sessions[0]!.provider === "anthropic" && !again.root.textContent!.includes("used again"));
  await until(focusLeftNotice);
  await until(() => said.get().text === "Fix the form is back on Anthropic.");
});

test("Wait on a session out of credit says to add credit, not to wait for a reset", async (t) => {
  const { app, s } = await desk(t, { state: "limited", limit: { reason: "billing" } });
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Claude's credit has run out"));
  await settled(() => button(view.root, "Wait").click());
  assert.ok(view.root.textContent!.includes("Waiting for Claude's credit. Once you've added credit, send the session a message to carry on."));
  assert.ok(!view.root.textContent!.includes("reset"));
});

test("credit that ran out ends when the person says it is added, and the sessions moved off are then offered the way back", async (t) => {
  const { host, app } = await desk(t, { provider: "loc", movedFrom: "anthropic", state: "idle" });
  host.limits = { limited: true, reason: "billing" };
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Claude's credit has run out"));
  assert.ok(view.root.textContent!.includes("Fix the form is on another provider meanwhile. Once you've added credit, move it back to Anthropic from here."));
  await press(button(view.root, "I've added credit"));
  await until(() => view.root.textContent!.includes("Claude can be used again"));
  assert.ok(host.calls.some((c) => c.method === "limits.clear"));
  await until(() => document.activeElement === button(view.root, "Move 1 session back"));
  await press(button(view.root, "Move 1 session back"));
  await until(() => host.sessions[0]!.provider === "anthropic");
});

test("Not now on credit that ran out still offers the way back once Claude can be used again", async (t) => {
  const { host, app } = await desk(t, { provider: "loc", movedFrom: "anthropic", state: "idle" });
  host.limits = { limited: true, reason: "billing" };
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("I've added credit"));
  await press(button(view.root, "Not now"));
  assert.ok(!view.root.textContent!.includes("I've added credit"));
  await settled(() => host.setLimits({ limited: false }));
  await until(() => view.root.textContent!.includes("Claude can be used again"));
});

test("a limit with a reset time, or on a host before minor 23, is not offered to end by hand", async (t) => {
  const { host, app } = await desk(t, { provider: "loc", movedFrom: "anthropic", state: "idle" });
  host.limits = { limited: true, reason: "billing" };
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  // The notice has loaded: what follows takes it away, not keeps it from loading.
  await until(() => view.root.textContent!.includes("I've added credit"));
  await settled(() => host.setLimits({ limited: true, reason: "rate_limit", resetsAt: Math.floor(Date.now() / 1000) + 3600 }));
  await until(() => !view.root.textContent!.includes("Claude's"));
  await settled();
  assert.ok(!view.root.textContent!.includes("Claude's usage limit is reached"), "it ends at its reset time");
  view.unmount();

  const old = new FakeHost();
  old.minor = 22;
  const p = old.addProject("orchard", "/o");
  old.addSession(p.id, "Fix the form", { termId: undefined, provider: "loc", movedFrom: "anthropic", state: "idle" });
  old.providers = [local];
  old.limits = { limited: true, reason: "billing" };
  const client = createClient(old.connect);
  const oldApp = deskController(client, memoryStorage());
  t.after(() => (oldApp.dispose(), client.close()));
  await until(() => oldApp.state.sessions !== undefined);
  oldApp.store.set({ projectId: p.id });
  const oldView = await mount(h(App.Provider, { value: oldApp }, h(SessionsTool, {})));
  t.after(() => oldView.unmount());
  await until(() => old.calls.some((c) => c.method === "limits.get"));
  await settled();
  assert.ok(!oldView.root.textContent!.includes("I've added credit"), "an older host has no limits.clear");
  // Once it can be used again, the same window offers the way back.
  await settled(() => old.setLimits({ limited: false }));
  await until(() => oldView.root.textContent!.includes("Claude can be used again"));
});

test("Add a provider in a limit's notice opens Settings with the focus on the field a provider is added from", async (t) => {
  const { host, app, s } = await desk(t, { state: "limited", limit: { reason: "billing" } });
  host.providers = [];
  await app.readProviders();
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Add a provider in Settings"));
  await press(button(view.root, "Add a provider"));
  assert.equal(app.state.settingsPage, "providers");
  const settings = await mount(h(App.Provider, { value: app }, h(SettingsTab, {})));
  t.after(() => settings.unmount());
  await until(() => {
    const label = [...settings.root.querySelectorAll("label")].find((l) => l.textContent === "Add");
    return !!label && document.activeElement === settings.root.querySelector(`[id="${label.getAttribute("for")}"]`);
  });
  settings.unmount();
  // Settings opened again by other ways goes to no setting.
  assert.equal(app.state.settingsSeek, undefined);
});
