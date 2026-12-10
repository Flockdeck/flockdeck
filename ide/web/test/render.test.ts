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
import { SessionsTool } from "../src/sessions/Sessions.tsx";
import { SessionInfo, SessionTab } from "../src/sessions/SessionTab.tsx";
import { sendEscape } from "../src/sessions/actions.ts";
import { NewSession } from "../src/sessions/new/NewSession.tsx";
import { ConflictTab } from "../src/conflict/ConflictTab.tsx";
import { UpdateRow } from "../src/phone/more/UpdateRow.tsx";
import { PhoneTerminal } from "../src/phone/term/PhoneTerminal.tsx";
import { Cards } from "../src/phone/cards/Cards.tsx";

const settle = () => new Promise((r) => setTimeout(r, 30));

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

test("sessions of a closed project are listed under Other folders, and its folder opens again", async () => {
  const host = new FakeHost();
  const keep = host.addProject("orchard", "/work/orchard");
  const gone = host.addProject("quince", "/work/quince");
  host.addSession(keep.id, "Moves");
  host.addSession(gone.id, "Left running");
  const app = new Controller(createClient(host.connect), memoryStorage());
  await settle();
  // Closed elsewhere: the host keeps its sessions running.
  await app.transport.call("projects.close", { id: gone.id });
  app.store.set({ projects: (await app.transport.call("projects.list", {})).projects });
  const html = render(h(App.Provider, { value: app }, h(SessionsTool, {})));
  assert.match(html, /Other folders/);
  assert.match(html, /quince/);
  assert.match(html, /Left running/);
  assert.match(html, /Reopen folder/);
  await app.reopenProject(gone.id);
  assert.ok(app.state.projects?.some((p) => p.id === gone.id));
  assert.doesNotMatch(render(h(App.Provider, { value: app }, h(SessionsTool, {}))), /Other folders/);
  app.dispose();
});

test("the session header has an Esc button that sends Escape to the session's terminal", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "working", termId: "t1" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  await settle();
  assert.match(render(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id }))), />Press Esc</);
  const sent: unknown[] = [];
  const call = app.transport.call.bind(app.transport);
  app.transport.call = ((method: string, params: unknown) => {
    if (method === "term.input") sent.push(params);
    return call(method as never, params as never);
  }) as typeof app.transport.call;
  await sendEscape(app, s);
  assert.deepEqual(sent, [{ id: "t1", data: "\x1b" }]);
  app.dispose();
});

test("a watch-only device is told so where starting a session or resolving a conflict would be", async () => {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard");
  host.role = "watch";
  const app = new Controller(createClient(host.connect), memoryStorage());
  await settle();
  app.store.set({ projects: host.projects, projectId: project.id });
  assert.ok(app.watchOnly);
  const draw = (node: any) => render(h(App.Provider, { value: app }, node));
  assert.match(draw(h(NewSession, { checkout: undefined })), /This device can only watch\./);
  assert.match(draw(h(ConflictTab, { tab: { kind: "conflict", checkout: "", path: "a.txt" } as any })), /This device can only watch\./);
  assert.equal(draw(h(UpdateRow, {})), "");
  app.dispose();
});

test("on the phone, a session with no process offers Resume and nothing to type into", async () => {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard");
  // As a host restart leaves it: state unknown, no terminal.
  const s = host.addSession(project.id, "Kept", { state: "unknown", termId: undefined });
  // The text size is kept in the page's storage.
  (globalThis as { localStorage?: unknown }).localStorage ??= memoryStorage();
  const app = new Controller(createClient(host.connect), memoryStorage());
  await settle();
  const html = render(h(App.Provider, { value: app }, h(PhoneTerminal, { session: { ...s, termId: undefined } })));
  assert.match(html, /This session is not running/);
  assert.match(html, />Resume</);
  assert.doesNotMatch(html, /Type to Claude|Attach photo/);
  app.dispose();
});

test("a card answered at the desk while the phone was away still says so when it comes back", async () => {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(project.id, "Asks", { state: "waiting", waitingFor: "permission", tool: "Bash" });
  host.requests.push({ id: "r1", sessionId: s.id, kind: "permission", toolName: "Bash", toolInput: { command: "make" }, openedAt: "2026-12-05T10:00:00Z", outcome: "open" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  await settle();
  const cards = () => render(h(App.Provider, { value: app }, h(Cards, { session: s, onTerminal: () => {}, onBack: () => {} })));
  assert.match(cards(), />Allow</);
  // The screen goes while offline, and the card is answered at the desk.
  host.setRequest("r1", { outcome: "answeredAtDesk" });
  await settle();
  assert.match(cards(), /answered or dropped at the desk/);
  app.dispose();
});

test("the new session form offers an effort, and Session info says the one a session started with", async () => {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(project.id, "Thinks hard", { effort: "xhigh" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  await settle();
  app.store.set({ projects: host.projects, projectId: project.id });
  const draw = (node: any) => render(h(App.Provider, { value: app }, node));
  assert.match(draw(h(NewSession, { checkout: undefined })), /Effort/);
  const info = draw(h(SessionInfo, { sessionId: s.id }));
  assert.match(info, /xhigh \(set at start\)/);
  app.dispose();
});
