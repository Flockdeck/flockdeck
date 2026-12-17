// What the window keeps about sessions and their requests as they change and
// across a dropped connection, the notices it gives, and closing a project
// with sessions running.
import { test } from "node:test";
import assert from "node:assert/strict";
import type { PendingRequest } from "../../proto/ts/proto.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { keepRequests, settledKept, settledKeptAll } from "../src/sessions/requests.ts";
import { find, tabId } from "../src/app/layout.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { attachToSession, resume, sessionMenu, whyNoAttach } from "../src/sessions/actions.ts";
import { efforts } from "../src/sessions/model.ts";
import { body, browserNotifier, title, type Notifier } from "../src/notify/notify.ts";
import { confirmDialog, fakeDesk } from "./fakedesk.ts";
import { request } from "./request.ts";
import { holdNext } from "./hold.ts";
import { window } from "./dom.ts";

const settle = () => new Promise((r) => setTimeout(r, 30));

test("the notice that a session is waiting goes once it is not", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  host.setSession(s.id, { state: "waiting", waitingFor: "permission", tool: "Bash" });
  await settle();
  assert.equal(app.state.toast?.sessionId, s.id);
  // Answered in the terminal, or on another device.
  host.setSession(s.id, { state: "working", waitingFor: undefined });
  await settle();
  assert.equal(app.state.toast, undefined);
  app.dispose();
});

test("with several waiting, answering the one the notice names brings back the notice of one still waiting", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const a = host.addSession(p.id, "Moves", { state: "working" });
  const b = host.addSession(p.id, "Docs", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  host.setSession(a.id, { state: "waiting", waitingFor: "permission", tool: "Bash" });
  await settle();
  host.setSession(b.id, { state: "waiting", waitingFor: "permission", tool: "Edit" });
  await settle();
  // Moments apart, the two are one notice, which opens the one that waited first.
  assert.equal(app.state.toast?.text, "2 sessions are waiting: Moves and Docs");
  assert.equal(app.state.toast?.sessionId, a.id);
  host.setSession(b.id, { state: "working", waitingFor: undefined });
  await settle();
  assert.equal(app.state.toast?.sessionId, a.id);
  assert.equal(app.state.toast?.text, "Moves wants to use Bash");
  // One that finished its turn is no notice to bring back.
  host.setSession(a.id, { state: "working", waitingFor: undefined });
  await settle();
  assert.equal(app.state.toast, undefined);
  app.dispose();
});

test("the notice that a session is waiting goes once the session has ended", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  host.setSession(s.id, { state: "waiting", waitingFor: "permission", tool: "Bash" });
  await settle();
  assert.equal(app.state.toast?.sessionId, s.id);
  // Ended from another device while it waited.
  await app.transport.call("sessions.end", { id: s.id });
  await settle();
  assert.equal(app.state.sessions?.some((x) => x.id === s.id), false);
  assert.equal(app.state.toast, undefined);
  app.dispose();
});

test("a session ended while the window was away loses its tabs and terminal", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves");
  const transport = createClient(host.connect, { backoff: [0.01] });
  const app = deskController(transport, memoryStorage());
  await settle();
  app.openSession(s.id);
  app.open({ kind: "sessionInfo", sessionId: s.id });
  const gone: (string | undefined)[] = [];
  app.onTerminalGone((id) => gone.push(id));
  host.disconnect();
  host.sessions = host.sessions.filter((x) => x.id !== s.id);
  await settle();
  await settle();
  assert.equal(app.state.conn.status, "connected");
  assert.deepEqual(app.state.sessions, []);
  assert.equal(find(app.state.layout, tabId({ kind: "session", sessionId: s.id })), undefined);
  assert.equal(find(app.state.layout, tabId({ kind: "sessionInfo", sessionId: s.id })), undefined);
  assert.deepEqual(gone, [s.termId]);
  app.dispose();
});

test("an image is not uploaded to a session that is not running, and goes to its current terminal", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  // Kept across a host restart: listed, with no process.
  const kept = host.addSession(p.id, "Kept", { termId: undefined });
  const live = host.addSession(p.id, "Live");
  const transport = createClient(host.connect);
  const calls: [string, unknown][] = [];
  const call = transport.call.bind(transport);
  transport.call = ((m: never, params: never) => (calls.push([m, params]), call(m, params))) as typeof transport.call;
  const app = deskController(transport, memoryStorage());
  await settle();
  const png = () => new File([new Uint8Array([1, 2, 3])], "shot.png", { type: "image/png" });

  assert.match(whyNoAttach(kept) ?? "", /not running/);
  await attachToSession(app, kept, png());
  assert.ok(!calls.some(([m]) => m === "sessions.attachImage"));
  assert.match(app.state.toast?.text ?? "", /not running/);

  // Restarted while the picker was open: the path goes to the new terminal.
  const stale = { ...live };
  host.setSession(live.id, { termId: "t-new" });
  await settle();
  await attachToSession(app, stale, png());
  const typed = calls.filter(([m]) => m === "term.input").map(([, x]) => (x as { id: string }).id);
  assert.deepEqual(typed, ["t-new"]);
  app.dispose();
});

test("answered requests are kept only as far back as a screen shows them", () => {
  const req = (id: string, sessionId: string, minute: number, outcome: PendingRequest["outcome"]): PendingRequest => ({
    id, sessionId, kind: "permission", toolName: "Bash", toolInput: {}, openedAt: `2026-12-10T10:${String(minute).padStart(2, "0")}:00Z`, outcome,
  });
  const old = Array.from({ length: settledKept + 5 }, (_, i) => req(`a${i}`, "s1", i, "confirmed"));
  const list = [req("open-old", "s1", 0, "open"), ...old, req("b1", "s2", 0, "confirmed")];
  const kept = keepRequests(list);
  // Open ones always, the newest answered per session, and other sessions' own.
  assert.ok(kept.some((r) => r.id === "open-old"));
  assert.ok(kept.some((r) => r.id === "b1"));
  assert.equal(kept.filter((r) => r.sessionId === "s1" && r.outcome !== "open").length, settledKept);
  assert.ok(!kept.some((r) => r.id === "a0"));
  assert.ok(kept.some((r) => r.id === `a${settledKept + 4}`));
  // The order is left as it was.
  assert.deepEqual(kept.map((r) => r.id), list.filter((r) => kept.includes(r)).map((r) => r.id));
});

// Sessions end and new ones start all day, each answered a few times: the
// window keeps as many answered requests as the host does, the newest.
test("answered requests are kept up to the host's number in all, however many sessions came and went", () => {
  const list: PendingRequest[] = [];
  for (let s = 0; s < 60; s++) {
    for (let i = 0; i < 4; i++) {
      list.push({ id: `s${s}-${i}`, sessionId: `s${s}`, kind: "permission", toolName: "Bash", toolInput: {}, openedAt: new Date(Date.UTC(2026, 11, 10, 9, s, i)).toISOString(), outcome: "confirmed" });
    }
  }
  list.push({ id: "open-first", sessionId: "s0", kind: "permission", toolName: "Bash", toolInput: {}, openedAt: list[0]!.openedAt, outcome: "open" });
  const kept = keepRequests(list);
  assert.equal(kept.filter((r) => r.outcome !== "open").length, settledKeptAll);
  assert.ok(kept.some((r) => r.id === "open-first"), "an open request is kept however old");
  assert.ok(kept.some((r) => r.id === "s59-3") && !kept.some((r) => r.id === "s0-0"), "the newest are kept");
});

test("a finished turn is told only when asked for, and its notice stays", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "working" });
  const storage = memoryStorage();
  const app = deskController(createClient(host.connect), storage);
  const toast = () => app.state.toast;
  let shown = 0;
  app.notifier = { permission: () => "granted", ask: async () => "granted", show: () => (shown++, true) };
  await settle();
  assert.equal(app.state.notify.finished, false);
  host.setSession(s.id, { state: "idle" });
  await settle();
  assert.equal(toast(), undefined);

  app.setNotify({ finished: true, browser: true });
  host.setSession(s.id, { state: "working" });
  host.setSession(s.id, { state: "idle" });
  await settle();
  assert.equal(toast()?.text, "Moves has finished");
  assert.equal(shown, 1);
  // Unlike a waiting notice, it is not taken back by the next change.
  host.setSession(s.id, { state: "idle", tool: undefined });
  await settle();
  assert.equal(toast()?.text, "Moves has finished");
  // The setting is kept with the others.
  assert.equal(deskController(createClient(host.connect), storage).state.notify.finished, true);
  app.dispose();
});

test("the phone's notices follow the session its screen shows, not the desk's tabs", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const desk = host.addSession(p.id, "On a desk tab", { state: "working" });
  const phone = host.addSession(p.id, "On the phone", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage());
  let shown = 0;
  app.notifier = { permission: () => "granted", ask: async () => "granted", show: () => (shown++, true) };
  await settle();
  app.setNotify({ browser: true });
  // The layout kept from the desk has a session open; the phone shows another.
  app.open({ kind: "session", sessionId: desk.id });
  app.showing = () => [phone.id];
  host.setSession(phone.id, { state: "waiting", waitingFor: "permission", tool: "Bash" });
  await settle();
  assert.equal(app.state.toast, undefined);
  assert.equal(shown, 0);
  host.setSession(desk.id, { state: "waiting", waitingFor: "permission", tool: "Bash" });
  await settle();
  assert.equal((app.state.toast as { sessionId?: string } | undefined)?.sessionId, desk.id);
  assert.equal(shown, 1);
  app.dispose();
});

test("a session just started is listed at once, even if the list cannot be read again", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  const s = await app.transport.call("sessions.start", { projectId: p.id, checkout: "", name: "New", cols: 80, rows: 24 });
  host.failing.add("sessions.list");
  app.store.set({ sessions: [] });
  app.keepSession(s);
  await app.loadSessions();
  assert.deepEqual(app.state.sessions?.map((x) => x.id), [s.id]);
  // One already listed keeps what the host sent since.
  app.keepSession({ ...s, name: "Stale" });
  assert.equal(app.state.sessions?.length, 1);
  assert.equal(app.state.sessions?.[0]?.name, "New");
  app.dispose();
});

test("Fork asks the host for a new session on a copy and opens it", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.earlier.push({ conversationId: "c-old", title: "Retry button", updatedAt: "2026-12-01T10:00:00Z" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  app.store.set({ projectId: p.id });
  await resume(app, p.id, "c-old", true);
  const call = host.calls.find((c) => c.method === "sessions.resume");
  assert.equal(call?.params.fork, true);
  const opened = app.activeTab();
  const s = app.state.sessions?.find((x) => opened?.kind === "session" && x.id === opened.sessionId);
  assert.equal(s?.name, "Fork of Retry button");
  // Resume says nothing of a fork.
  await resume(app, p.id, "c-old");
  assert.equal(host.calls.filter((c) => c.method === "sessions.resume").at(-1)?.params.fork, undefined);
  app.dispose();
});

test("the effort levels offered are the ones claude takes", () => {
  assert.deepEqual(efforts.map((e) => e.value), ["", "low", "medium", "high", "xhigh", "max"]);
});

test("next waiting passes over a session of a closed project", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const shut = host.addProject("shut", "/work/shut");
  const before = new Date(Date.now() - 60_000).toISOString();
  const here = host.addSession(p.id, "Here", { state: "waiting", waitingFor: "question", stateSince: new Date().toISOString() });
  // Waiting longest, so it came first.
  host.addSession(shut.id, "Away", { state: "waiting", waitingFor: "question", stateSince: before });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  await app.transport.call("projects.close", { id: shut.id });
  await app.reload();
  await settle();
  app.nextWaiting(1);
  assert.ok(find(app.state.layout, tabId({ kind: "session", sessionId: here.id })), "the reachable waiting session was not opened");
  app.dispose();
});

test("next waiting with nothing waiting, and next session with nothing open, say so rather than doing nothing", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  app.nextSession(1);
  assert.equal(app.state.toast?.text, "No session is open.");
  host.addSession(p.id, "Busy", { state: "working" });
  await app.reload();
  await settle();
  app.nextWaiting(1);
  assert.equal(app.state.toast?.text, "No session is waiting.");
  assert.equal(app.activeTab(), undefined);
  app.dispose();
});

test("the checkout Review shows is the open project's", async () => {
  const host = new FakeHost();
  const a = host.addProject("orchard", "/work/orchard");
  const b = host.addProject("shed", "/work/shed");
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  app.switchProject(a.id);
  app.showReview("/work/orchard-wt");
  assert.equal(app.state.reviewCheckout, "/work/orchard-wt");
  // Kept, Review asked the next project for the checks of a folder of this one.
  app.switchProject(b.id);
  assert.equal(app.state.reviewCheckout, "");
  app.dispose();
});

test("a closed project's session offers to reopen its folder", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const shut = host.addProject("shut", "/work/shut");
  const s = host.addSession(shut.id, "Away", { state: "waiting", waitingFor: "question" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  app.switchProject(p.id);
  await app.transport.call("projects.close", { id: shut.id });
  await app.reload();
  // As the notice's Open does: it used to say only to open the folder again.
  app.openSession(s.id);
  await settle();
  const d = app.state.dialog;
  assert.ok(d?.kind === "confirm" && d.action === "Reopen project", `dialog: ${JSON.stringify(d)}`);
  await d.run();
  await settle();
  assert.equal(app.state.projectId, shut.id);
  assert.ok(find(app.state.layout, tabId({ kind: "session", sessionId: s.id })), "the session was not opened");
  app.dispose();
});

test("the window follows requests, and its answer stays sent until the host says more", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Validate", { state: "working" });
  host.requests.push(request({ id: "r1", sessionId: s.id }));
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  await settle();
  assert.equal(app.state.requests.length, 1);
  await app.answer("r1", { decision: "allow", at: "now" });
  await settle();
  assert.equal(app.state.requests[0]!.outcome, "sent");
  host.setRequest("r1", { outcome: "confirmed" });
  await settle();
  assert.equal(app.state.requests[0]!.outcome, "confirmed");
  // An answer the host refuses is not remembered as sent.
  await assert.rejects(app.answer("r1", { decision: "deny", at: "later" }));
  assert.equal(app.state.answers["r1"]!.decision, "allow");
});

test("notices follow this client's settings, and the browser's says nothing about the work", async () => {
  const made: [string, NotificationOptions | undefined][] = [];
  class Fake {
    static permission = "granted";
    onclick: (() => void) | null = null;
    constructor(t: string, o?: NotificationOptions) {
      made.push([t, o]);
    }
    close() {}
  }
  assert.equal(browserNotifier(Fake as unknown as typeof Notification).show(), true);
  assert.deepEqual([made[0]![0], made[0]![1]!.body], [title, body]);
  assert.deepEqual([title, body], ["Flockdeck", "Something needs you"]);
  // With Show session names on, the text the window gives.
  assert.equal(browserNotifier(Fake as unknown as typeof Notification).show(undefined, "Docs is waiting"), true);
  assert.ok(made[1]![1]!.body === "Docs is waiting");
  assert.equal(browserNotifier(undefined).show(), false);

  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Secret name", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  let shownCount = 0;
  const notifier: Notifier = { permission: () => "granted", ask: async () => "granted", show: () => (shownCount++, true) };
  app.notifier = notifier;
  await settle();
  app.setNotify({ inApp: false, browser: true });
  host.setSession(s.id, { state: "waiting" });
  await settle();
  assert.equal(app.state.toast, undefined);
  assert.equal(shownCount, 1);
});

test("a browser notification is taken back once every session it stands for has been answered", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const a = host.addSession(p.id, "A", { state: "working" });
  const b = host.addSession(p.id, "B", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  let cleared = 0;
  app.notifier = { permission: () => "granted", ask: async () => "granted", show: () => true, clear: () => void cleared++ };
  await settle();
  app.setNotify({ inApp: false, browser: true });
  host.setSession(a.id, { state: "waiting" });
  await settle();
  // Within the burst: the one notification stands for both.
  host.setSession(b.id, { state: "waiting" });
  await settle();
  host.setSession(a.id, { state: "working" });
  await settle();
  assert.equal(cleared, 0, "B still waits");
  host.setSession(b.id, { state: "working" });
  await settle();
  assert.equal(cleared, 1);
  // The browser's own is closed.
  let closed = 0;
  class Fake {
    static permission = "granted";
    onclick: (() => void) | null = null;
    close() {
      closed++;
    }
  }
  const real = browserNotifier(Fake as unknown as typeof Notification);
  real.show();
  real.clear!();
  assert.equal(closed, 1);
  app.dispose();
  app.transport.close();
});

test("closing a project with things running asks, with the counts", async () => {
  const x = await fakeDesk();
  x.host.addSession(x.p.id, "work");
  // Stopped, so not counted as running, and ended with the rest.
  x.host.addSession(x.p.id, "done", { state: "exited" });
  await x.t.call("term.open", { projectId: x.p.id, checkout: "", cols: 80, rows: 8 });
  await x.app.loadSessions();
  await x.app.closeProject(x.p.id);
  assert.equal(x.called("projects.close"), 0);
  const d = confirmDialog(x.app);
  assert.match(d.text, /1 Claude session and 1 shell/);
  await d.other!.run();
  assert.equal(x.called("sessions.end"), 2);
  assert.ok(!x.app.state.sessions?.some((s) => s.projectId === x.p.id), "a session of the closed project is still listed");
  assert.equal(x.called("term.close"), 1);
  assert.equal(x.called("projects.close"), 1);
  x.done();
});

test("git status is read again for a session's work in the checkout shown, not for one in another worktree or a rename", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const here = host.addSession(p.id, "Here", { state: "working" });
  const away = host.addSession(p.id, "Away", { state: "working", checkout: "/work/orchard-wt/side" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  app.store.set({ projectId: p.id, checkout: "" });
  await new Promise((r) => setTimeout(r, 300));
  const reads = () => host.calls.filter((c) => c.method === "vcs.status").length;
  const before = reads();
  for (let i = 0; i < 5; i++) {
    host.setSession(away.id, { state: i % 2 ? "working" : "idle" });
    await new Promise((r) => setTimeout(r, 300));
  }
  host.setSession(here.id, { name: "Renamed" });
  await new Promise((r) => setTimeout(r, 300));
  assert.equal(reads(), before, "work in another worktree, or a new name, reads no status");
  host.setSession(here.id, { state: "idle" });
  await new Promise((r) => setTimeout(r, 300));
  assert.equal(reads(), before + 1, "a turn ending where the window looks reads it once");
  app.dispose();
});

// The host may read the list before a session starts and answer after the
// session's event has arrived: the list must not take the session away.
test("a session that starts while the list is read again stays listed", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Moves", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  // The list's answer, read now, is held back until after the event.
  const release = holdNext(app.transport, "sessions.list");
  const reading = app.loadSessions();
  await settle();
  const later = host.addSession(p.id, "Later", { state: "working" });
  host.emit("session.changed", { ...later });
  await settle();
  release();
  await reading;
  assert.deepEqual(app.state.sessions?.map((s) => s.name), ["Moves", "Later"]);
  app.dispose();
});

// Two reads of the list can be answered out of order: a patched answer is
// checked before it is used, and one the same as before is not. The list
// read first, which still has a session that has since ended, must not
// replace the newer one.
test("a list read before a session ended does not bring it back when its answer comes last", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Stays", { state: "working" });
  const ends = host.addSession(p.id, "Ends", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  const release = holdNext(app.transport, "sessions.list");
  const reading = app.loadSessions();
  await settle();
  await app.transport.call("sessions.end", { id: ends.id });
  await settle();
  release();
  await reading;
  assert.deepEqual(app.state.sessions?.map((s) => s.name), ["Stays"]);
  app.dispose();
});

test("the session menu's Attach images... takes several, and types their paths in the order picked", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Live");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settle();
  let picker: HTMLInputElement | undefined;
  const proto = window.HTMLInputElement.prototype;
  const click = proto.click;
  proto.click = function (this: HTMLInputElement) {
    picker = this;
  } as typeof click;
  t.after(() => (proto.click = click));
  sessionMenu(app, app.state.sessions!.find((x) => x.id === s.id)!).find((m) => m.label === "Attach images...")!.run();
  assert.ok(picker?.multiple, "the picker takes several images");
  const png = (name: string) => new File([new Uint8Array([1, 2, 3])], name, { type: "image/png" });
  Object.defineProperty(picker, "files", { value: [png("one.png"), png("two.png")] });
  await (picker!.onchange as () => Promise<void>)();
  const typed = host.terminals.get(s.termId!)!.input;
  assert.ok(typed.indexOf("one.png") >= 0 && typed.indexOf("one.png") < typed.indexOf("two.png"), typed);
});
