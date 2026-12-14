import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { Provider } from "../../proto/ts/proto.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { SessionTab } from "../src/sessions/SessionTab.tsx";
import { SessionsTool } from "../src/sessions/Sessions.tsx";
import { NewSession } from "../src/sessions/new/NewSession.tsx";
import { dot, filterOf, stateLine } from "../src/sessions/model.ts";
import { continueChoices, limitTitle, resetText } from "../src/limits/model.ts";
import { deskController } from "./deskapp.ts";
import { fakeDesk } from "./fakedesk.ts";
import { button, mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const local: Provider = { id: "loc", name: "Local", kind: "ollama", model: "qwen3:30b", port: 11435 };
const service: Provider = { id: "svc", name: "Service", kind: "custom", baseUrl: "http://127.0.0.1:8080", model: "glm" };

/** A desk on a fake host whose one project has one session, with no terminal so none is drawn. */
async function desk(t: { after(f: () => void): void }, session: Parameters<FakeHost["addSession"]>[2]) {
  const host = new FakeHost();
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
  assert.match(limitTitle({ reason: "rate_limit", resetsAt: today }, now), /^Claude's usage limit is reached until 18:00$/);
  assert.match(resetText(tuesday, now), /^16 Dec 09:30$/);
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

test("a session that ran out asks before it moves: Continue locally resumes it on the provider, Wait leaves it", async (t) => {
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
  await until(() => again.root.textContent!.includes("Continue locally"));
  await settled(() => button(again.root, "Continue locally").click());
  await until(() => host.calls.some((c) => c.method === "sessions.moveTo"));
  assert.deepEqual(host.calls.find((c) => c.method === "sessions.moveTo")!.params, { id: s.id, provider: "loc" });
  await until(() => host.sessions[0]!.provider === "loc" && host.sessions[0]!.movedFrom === "anthropic");
});

test("once the limit resets, the sessions that moved off Anthropic are offered the way back", async (t) => {
  const { host, app } = await desk(t, { provider: "loc", movedFrom: "anthropic", state: "idle" });
  host.limits = { limited: true, reason: "usage", resetsAt: Math.floor(Date.now() / 1000) + 3600 };
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => host.calls.some((c) => c.method === "limits.get"));
  await settled();
  assert.ok(!view.root.textContent!.includes("has reset"), "not while it is still limited");

  await settled(() => host.setLimits({ limited: false }));
  await until(() => view.root.textContent!.includes("Claude's usage limit has reset"));
  await settled(() => button(view.root, "Move 1 session back").click());
  await until(() => host.sessions[0]!.provider === "anthropic");
  assert.equal(host.sessions[0]!.movedFrom, undefined);
  await until(() => !view.root.textContent!.includes("has reset"));
});

test("New session warns before starting on Anthropic while it has run out, and not on another provider", async (t) => {
  const { host, app, p, done } = await fakeDesk();
  t.after(done);
  host.providers = [service];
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
