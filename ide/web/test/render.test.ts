// Components drawn to HTML. Their stylesheets load as empty modules
// (scripts/css-stub.mjs), so this runs without a browser.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { render } from "preact-render-to-string";
import { Frame } from "../src/phone/app/PhoneShell.tsx";
import { createNav } from "../src/phone/app/nav.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { ProjectsTab } from "../src/projects/ProjectsTab.tsx";
import { SessionInfo, SessionTab } from "../src/sessions/SessionTab.tsx";
import { sendEscape } from "../src/sessions/actions.ts";
import { NewSession } from "../src/sessions/new/NewSession.tsx";
import { ConflictTab } from "../src/conflict/ConflictTab.tsx";
import { UpdateRow } from "../src/phone/more/UpdateRow.tsx";
import { PhoneTerminal } from "../src/phone/term/PhoneTerminal.tsx";
import { Controls } from "../src/phone/term/Controls.tsx";
import { FakeTerm } from "../src/phone/term/fake.ts";
import { Cards } from "../src/phone/cards/Cards.tsx";
import { Start } from "../src/phone/start/Start.tsx";
import { reason, roster } from "../src/phone/sessions/groups.ts";
import type { Device } from "../../proto/ts/proto.ts";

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
  const app = deskController(createClient(host.connect), memoryStorage());
  app.store.set({ projects: host.projects });
  const html = render(h(App.Provider, { value: app }, h(ProjectsTab, {})));
  assert.match(html, /title="Not connected"/);
  assert.doesNotMatch(html, /can only watch/);
  app.dispose();
});

test("the session header's Interrupt sends Escape to the session's terminal, as its hint says", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "working", termId: "t1" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  const html = render(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  assert.match(html, /title="Sends Esc to Claude, which stops its turn"[^>]*>Interrupt</);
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

test("a watch-only device is told so, and how to become an owner, and is not sent to a terminal it cannot type in", async () => {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(project.id, "Asks", { state: "waiting", waitingFor: "permission", tool: "AskUserQuestion" });
  const questions = [{ question: "Which?", header: "Pick", multiSelect: false, options: [{ label: "A", description: "" }, { label: "B", description: "" }] }];
  host.requests.push({ id: "q1", sessionId: s.id, kind: "question", toolName: "AskUserQuestion", toolInput: { questions }, openedAt: "2026-12-05T10:00:00Z", outcome: "open" });
  host.role = "watch";
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  app.store.set({ projects: host.projects, projectId: project.id });
  assert.ok(app.watchOnly);
  const draw = (node: any) => render(h(App.Provider, { value: app }, node));
  assert.match(draw(h(NewSession, { checkout: undefined })), /Only an Owner device can do this\./);
  assert.match(draw(h(ConflictTab, { tab: { kind: "conflict", checkout: "", path: "a.txt" } as any })), /Only an Owner device can do this\./);
  assert.equal(draw(h(UpdateRow, {})), "");
  assert.match(draw(h(Start, { onStarted: () => {} })), /make it an Owner: on .+, open Settings > Devices and choose Make Owner\./);
  const cards = draw(h(Cards, { session: s, onTerminal: () => {}, onBack: () => {} }));
  assert.match(cards, /Only an Owner device can do this\./);
  assert.doesNotMatch(cards, /answer it there|use the terminal/);
  app.dispose();
});

test("on the phone, a session with no process offers Resume and nothing to type into", async () => {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard");
  // As a host restart leaves it: state unknown, no terminal.
  const s = host.addSession(project.id, "Kept", { state: "unknown", termId: undefined });
  // The text size is kept in the page's storage.
  (globalThis as { localStorage?: unknown }).localStorage ??= memoryStorage();
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  const html = render(h(App.Provider, { value: app }, h(PhoneTerminal, { session: { ...s, termId: undefined } })));
  assert.match(html, /This session is not running/);
  assert.match(html, />Resume</);
  assert.doesNotMatch(html, /Type to Claude|Attach photos/);
  app.dispose();
});

test("a session the host is starting again says so on the desk and the phone, with no Resume to press, and is listed as working", async () => {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(project.id, "Kept", { state: "unknown", termId: undefined, resuming: true });
  const stopped = host.addSession(project.id, "Stopped", { state: "exited", termId: "t2", resuming: true });
  (globalThis as { localStorage?: unknown }).localStorage ??= memoryStorage();
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  for (const html of [
    render(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id }))),
    render(h(App.Provider, { value: app }, h(PhoneTerminal, { session: { ...s, termId: undefined } }))),
  ]) {
    assert.match(html, /Flockdeck is starting this session again\. It resumes its conversation\./);
    assert.doesNotMatch(html, />Resume<|not running/);
    // What cannot be done until it runs says why.
    if (/Interrupt/.test(html)) assert.match(html, /title="The session is starting again"/);
  }
  assert.match(render(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id }))), /starting again/);
  // One whose Claude Code ended unexpectedly, while the host waits to start it again.
  for (const html of [render(h(App.Provider, { value: app }, h(SessionTab, { sessionId: stopped.id }))), render(h(App.Provider, { value: app }, h(PhoneTerminal, { session: stopped })))]) {
    assert.doesNotMatch(html, /Claude exited|>Resume</);
  }
  assert.deepEqual(
    roster([s]).map((g) => g.title),
    ["Working"],
  );
  assert.equal(reason(s, "orchard"), "starting again");
  app.dispose();
});

test("the phone's field for Claude keeps the lines of a paste, and leaves case and spelling as typed", async () => {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(project.id, "Moves", { state: "working", termId: "t1" });
  (globalThis as { localStorage?: unknown }).localStorage ??= memoryStorage();
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  const html = render(h(App.Provider, { value: app }, h(Controls, { t: new FakeTerm(), session: s, asking: false, send: async () => {}, onError: () => {} })));
  // A one-line field drops the line breaks of what is pasted into it.
  const field = /<textarea[^>]*aria-label="Type to Claude"[^>]*>/.exec(html)?.[0] ?? "";
  assert.ok(field, "the field is a text area");
  for (const off of [/autocapitalize="off"/, /autocorrect="off"/, /spellcheck="false"/]) assert.match(field, off);
  app.dispose();
});

// The session's Rename and End session share the terminal tools' row, which
// leaves the terminal a line more.
test("the phone's terminal tools take one row, with the session's own tools at its end", async () => {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(project.id, "Moves", { state: "working", termId: "t1" });
  (globalThis as { localStorage?: unknown }).localStorage ??= memoryStorage();
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  const tools = h("button", { type: "button" }, "Rename");
  const html = render(h(App.Provider, { value: app }, h(Controls, { t: new FakeTerm(), session: s, asking: false, send: async () => {}, onError: () => {}, tools })));
  assert.equal(html.split('class="phone-term-tools"').length, 2, "one row");
  assert.match(html, /class="phone-term-tools">.*Find.*Rename<\/button><\/div>/s);
  app.dispose();
});

test("a card answered at the desk while the phone was away still says so when it comes back", async () => {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(project.id, "Asks", { state: "waiting", waitingFor: "permission", tool: "Bash" });
  host.requests.push({ id: "r1", sessionId: s.id, kind: "permission", toolName: "Bash", toolInput: { command: "make" }, openedAt: "2026-12-05T10:00:00Z", outcome: "open" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  const cards = () => render(h(App.Provider, { value: app }, h(Cards, { session: s, onTerminal: () => {}, onBack: () => {} })));
  assert.match(cards(), />Allow</);
  // The screen goes while offline, and the card is answered at the desk.
  host.setRequest("r1", { outcome: "answeredAtDesk" });
  await settle();
  assert.match(cards(), /answered or dropped on the desktop/);
  app.dispose();
});

test("the new session form offers an effort, and Session info says the one a session started with", async () => {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(project.id, "Thinks hard", { effort: "xhigh" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  app.store.set({ projects: host.projects, projectId: project.id });
  const draw = (node: any) => render(h(App.Provider, { value: app }, node));
  assert.match(draw(h(NewSession, { checkout: undefined })), /Effort/);
  const info = draw(h(SessionInfo, { sessionId: s.id }));
  assert.match(info, /xhigh \(set at start\)/);
  app.dispose();
});

test("a device paired by email is made an Owner by comparing codes, and only at the computer", async () => {
  const { DeviceActions } = await import("../src/devices/Devices.tsx");
  const { RemoteContext } = await import("../src/devices/Remote.tsx");
  const { ownerAtComputer } = await import("../src/devices/model.ts");
  const device: Device = { id: "d1", name: "phone", role: "watch", addedBy: "email", addedAt: "", safetyCode: [], fingerprint: "f", needsCode: true };
  const here = render(h(DeviceActions, { device, onAsk: () => {} }));
  assert.match(here, /Compare codes, then make Owner/);
  assert.doesNotMatch(here, /disabled/);
  const remoteInfo = { machineId: "m", leave: () => {}, forget: () => {}, trouble: undefined };
  const there = render(h(RemoteContext.Provider, { value: remoteInfo }, h(DeviceActions, { device, onAsk: () => {} })));
  assert.match(there, /disabled/);
  assert.ok(there.includes(ownerAtComputer));
  const linked = render(h(DeviceActions, { device: { ...device, addedBy: "shell", needsCode: false }, onAsk: () => {} }));
  assert.match(linked, /Make Owner/);
});
