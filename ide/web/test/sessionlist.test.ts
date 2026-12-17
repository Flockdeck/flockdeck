// The Sessions list and Needs you: sessions grouped and ordered by state,
// pins, keys to switch, what each changed, prompts queued for later, earlier
// conversations read, searched and exported, and how long each has waited.
import { button, mount, settled, until, window } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { SessionsTool, NeedsYou, whereLine } from "../src/sessions/Sessions.tsx";
import { sessionMenu, restartText, queuedLost, queuePrompt } from "../src/sessions/actions.ts";
import { Roster } from "../src/phone/sessions/Roster.tsx";
import { Start } from "../src/phone/start/Start.tsx";
import { actionFor } from "../src/app/shortcuts.ts";
import { press } from "./keys.ts";
import { SessionTab, SessionInfo } from "../src/sessions/SessionTab.tsx";
import { SessionBranch } from "../src/sessions/SessionBranch.tsx";
import { QueuedLine } from "../src/sessions/Queue.tsx";
import { QueueForm } from "../src/sessions/QueueForm.tsx";
import { NewSession } from "../src/sessions/new/NewSession.tsx";
import { TeamTab } from "../src/team/TeamTab.tsx";
import { sessionMatches, stateGroups, listOrder, waitingCount, filterOf, stateCounts } from "../src/sessions/model.ts";
import { followTitle, titleFor } from "../src/app/favicon.ts";
import { createStore } from "../src/app/store.ts";
import type { Session } from "../../proto/ts/proto.ts";
import { ConversationTab, speakerChanges, usedLine } from "../src/sessions/Conversation.tsx";
import { keepGrouping } from "../src/sessions/grouping.ts";
import { tick, timersRunning } from "../src/app/now.ts";

test("a pinned session is listed first on the desk and the phone, and every device is told", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Docs");
  const later = host.addSession(p.id, "Login");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {}), h(Roster, { onOpen: () => {}, onBranch: () => {}, onStart: () => {}, onTeam: () => {} })));
  t.after(() => view.unmount());
  const desk = () => [...view.root.querySelectorAll(".session-row .list-title")].map((r) => r.textContent);
  const phone = () => [...view.root.querySelectorAll(".phone-row b")].map((r) => r.textContent);
  await until(() => desk().length === 2);
  assert.deepEqual(desk(), ["Docs", "Login"]);
  const pin = sessionMenu(app, app.state.sessions!.find((s) => s.id === later.id)!).find((m) => m.label === "Pin session to top")!;
  await settled(() => pin.run());
  await until(() => desk()[0] === "Login (pinned)");
  assert.deepEqual(desk(), ["Login (pinned)", "Docs"]);
  assert.equal(phone()[0], "Login (pinned)");
  assert.deepEqual(host.calls.filter((c) => c.method === "sessions.pin").map((c) => c.params), [{ id: later.id, pinned: true }]);
  const unpin = sessionMenu(app, app.state.sessions!.find((s) => s.id === later.id)!).find((m) => m.label === "Unpin session")!;
  await settled(() => unpin.run());
  await until(() => desk()[1] === "Login");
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
  const app = deskController(createClient(host.connect), memoryStorage());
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
  const app = deskController(createClient(host.connect), memoryStorage());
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

test("two windows queue for one session from the same view: the first is queued, the second is told why and queues nothing", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Login", { state: "working" });
  const desk = deskController(createClient(host.connect), memoryStorage());
  const phone = deskController(createClient(host.connect), memoryStorage());
  t.after(() => (desk.dispose(), phone.dispose()));
  await until(() => !!desk.state.sessions?.length && !!phone.state.sessions?.length);
  const seen = phone.state.sessions!.find((x) => x.id === s.id)!;
  assert.ok(await queuePrompt(desk, desk.state.sessions!.find((x) => x.id === s.id)!, "from the desk"));
  assert.equal(await queuePrompt(phone, seen, "from the phone"), false);
  assert.match(phone.state.toast?.text ?? "", /changed on another device meanwhile, so yours was not queued/);
  assert.equal(host.sessions.find((x) => x.id === s.id)!.queued, "from the desk");
  assert.deepEqual(host.calls.filter((c) => c.method === "sessions.queue").map((c) => c.params.was), ["", ""]);
});

test("a prompt queued on the desk is shown with Clear, which takes it away", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Login", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage());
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

test("Earlier searches what was said in the project's conversations, and opens or resumes what it finds", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const open = host.addSession(p.id, "Login");
  host.earlier.push({ conversationId: "c-old", title: "Upload form", updatedAt: "2026-12-01T10:00:00Z" });
  host.transcripts.set("c-old", "You: Add a Retry button\nClaude: The retry button is in.");
  host.transcripts.set(open.conversationId, "You: why does retry fail?");
  host.transcripts.set("c-none", "nothing here");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length);
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Earlier").click());
  const field = await (async () => {
    await until(() => !!view.root.querySelector(".earlier-search input"));
    return view.root.querySelector<HTMLInputElement>(".earlier-search input")!;
  })();
  await settled(() => {
    field.value = "RETRY";
    field.dispatchEvent(new InputEvent("input", { bubbles: true }));
  });
  await until(() => view.root.querySelectorAll(".earlier-snippet").length === 3);
  const rows = [...view.root.querySelectorAll<HTMLElement>(".earlier")];
  assert.deepEqual(rows.map((r) => r.querySelector(".list-title")!.textContent), ["Upload form", "Login"]);
  assert.deepEqual([...rows[0]!.querySelectorAll(".earlier-snippet")].map((s) => s.textContent), ["You: Add a Retry button", "Claude: The retry button is in."]);
  // The one a session holds opens that session; the other is resumed.
  await settled(() => button(rows[1]!, "Open").click());
  await until(() => app.activeTab()?.kind === "session");
  await settled(() => button(rows[0]!, "Resume").click());
  await until(() => host.calls.some((c) => c.method === "sessions.resume" && c.params.conversationId === "c-old"));
});

test("the phone's Earlier searches the conversations too, and opens the session that holds one", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const open = host.addSession(p.id, "Login");
  host.earlier.push({ conversationId: "c-old", title: "Upload form", updatedAt: "2026-12-01T10:00:00Z" });
  host.transcripts.set("c-old", "You: Add a Retry button");
  host.transcripts.set(open.conversationId, "You: why does retry fail?");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length);
  app.store.set({ projects: host.projects, projectId: p.id });
  let started = "";
  const view = await mount(h(App.Provider, { value: app }, h(Start, { onStarted: (id: string) => (started = id) })));
  t.after(() => view.unmount());
  await settled(() => button(view.root.querySelector(".seg")!, "Earlier").click());
  await until(() => !!view.root.querySelector(".phone-earlier"));
  const field = [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Search conversations")!;
  const input = document.getElementById(field.htmlFor) as HTMLInputElement;
  await settled(() => {
    input.value = "retry";
    input.dispatchEvent(new InputEvent("input", { bubbles: true }));
  });
  await until(() => view.root.querySelectorAll(".phone-earlier-snippet").length === 2);
  const rows = [...view.root.querySelectorAll<HTMLElement>(".phone-earlier")];
  await settled(() => button(rows[1]!, "Open").click());
  assert.equal(started, open.id);
  assert.ok(button(rows[0]!, "Resume"));
});

test("Export transcript saves the conversation as a Markdown file, from the session's menu and the Earlier list", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Login");
  host.transcripts.set(s.conversationId, "# Login\n\n## You\n\nFix the login\n");
  host.earlier.push({ conversationId: "c-old", title: "Upload form", updatedAt: "2026-12-01T10:00:00Z" });
  host.transcripts.set("c-old", "# Upload form\n");
  const saved: { name: string; text: string }[] = [];
  const create = URL.createObjectURL;
  const click = window.HTMLAnchorElement.prototype.click;
  let blob: Blob | undefined;
  URL.createObjectURL = (b: Blob) => ((blob = b), "blob:test");
  window.HTMLAnchorElement.prototype.click = function (this: HTMLAnchorElement) {
    void blob!.text().then((text) => saved.push({ name: this.download, text }));
  };
  t.after(() => {
    URL.createObjectURL = create;
    window.HTMLAnchorElement.prototype.click = click;
  });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length);
  const item = sessionMenu(app, app.state.sessions![0]!).find((m) => m.label === "Export transcript")!;
  await settled(() => item.run());
  await until(() => saved.length === 1);
  assert.deepEqual(saved[0], { name: `${s.conversationId}.md`, text: "# Login\n\n## You\n\nFix the login\n" });
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Earlier").click());
  await until(() => !!view.root.querySelector(".earlier"));
  await settled(() => button(view.root.querySelector(".earlier")!, "Export").click());
  await until(() => saved.length === 2);
  assert.deepEqual(saved[1], { name: "c-old.md", text: "# Upload form\n" });
});

test("why a session did not start again, or started fresh, is said on the desk's row and tab and on the phone", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const gone = "Flockdeck did not start this session again: its folder is gone.";
  const fresh = "The conversation was no longer stored, so this session started fresh.";
  const stopped = host.addSession(p.id, "Docs", { state: "unknown", termId: undefined, notice: gone });
  host.addSession(p.id, "Login", { notice: fresh });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(
    h(App.Provider, { value: app }, h(SessionsTool, {}), h(SessionTab, { sessionId: stopped.id }), h(Roster, { onOpen: () => {}, onBranch: () => {}, onStart: () => {}, onTeam: () => {} })),
  );
  t.after(() => view.unmount());
  const text = (selector: string) => [...view.root.querySelectorAll(selector)].map((r) => r.textContent ?? "");
  await until(() => text(".session-row").length === 2);
  assert.ok(text(".session-row").some((r) => r.includes(gone)), "the desk's row of the stopped session");
  assert.ok(text(".session-row").some((r) => r.includes(fresh)), "the desk's row of the fresh session");
  assert.ok(text(".session-head").some((r) => r.includes(gone)), "the session's tab");
  assert.ok(text(".phone-row").some((r) => r.includes(gone)), "the phone's row of the stopped session");
  assert.ok(text(".phone-row").some((r) => r.includes(fresh)), "the phone's row of the fresh session");
});

test("Queue prompt... in the session menu, and so in Search, opens the form in the session's header", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Login", { state: "working", termId: undefined });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length);
  app.store.set({ projects: host.projects, projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  t.after(() => view.unmount());
  await settled();
  assert.ok(view.root.querySelector(".queue-form") === null);
  await settled(() => sessionMenu(app, app.state.sessions![0]!).find((m) => m.label === "Queue prompt...")!.run());
  await until(() => !!view.root.querySelector(".queue-form"));
  await settled(() => button(view.root.querySelector(".queue-form")!, "Cancel").click());
  assert.ok(view.root.querySelector(".queue-form") === null);
  assert.equal(app.state.queueing, undefined);
});

test("the queue form opens with the focus in its field, Escape closes it, and the focus stays in the session's header", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Login", { state: "working", termId: undefined });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length);
  app.store.set({ projects: host.projects, projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  t.after(() => view.unmount());
  const open = button(view.root, "Queue prompt");
  await settled(() => (open.focus(), open.click()));
  await until(() => !!view.root.querySelector(".queue-form textarea"));
  const field = view.root.querySelector<HTMLTextAreaElement>(".queue-form textarea")!;
  await until(() => document.activeElement === field);
  await settled(() => field.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
  assert.ok(view.root.querySelector(".queue-form") === null);
  await until(() => {
    const at = document.activeElement;
    return !!at && at !== document.body && at.isConnected && !!at.closest(".session-tab");
  });
});

test("an empty Sessions list says what a session is and how to start one, as the phone's does", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions);
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".empty"));
  assert.equal(view.root.querySelector(".empty b")?.textContent, "No sessions yet");
  assert.match(view.root.querySelector(".empty")!.textContent!, /A session is Claude Code working in a project\. Start one with New session/);
  assert.ok([...view.root.querySelectorAll("button")].some((b) => b.textContent === "New session"));
});

const permission = (host: FakeHost, id: string, sessionId: string) => {
  const r = { id, sessionId, kind: "permission", toolName: "Bash", toolInput: { command: "make" }, openedAt: "2026-12-12T10:00:00Z", outcome: "open" } as const;
  host.requests.push({ ...r });
  host.emit("request.changed", { ...r });
};

test("Needs you answers a session's permission prompt in place; a Watch device only opens the session", { timeout: 20000 }, async (t) => {
  for (const role of ["owner", "watch"] as const) {
    const host = new FakeHost();
    host.role = role;
    const p = host.addProject("orchard", "/o");
    const s = host.addSession(p.id, "Builder", { state: "waiting", waitingFor: "permission", tool: "Bash" });
    permission(host, "r1", s.id);
    const app = deskController(createClient(host.connect), memoryStorage());
    t.after(() => app.dispose());
    await until(() => app.state.requests.length === 1);
    const view = await mount(h(App.Provider, { value: app }, h(NeedsYou, {})));
    t.after(() => view.unmount());
    await until(() => /Builder/.test(view.root.textContent!));
    const allow = () => [...view.root.querySelectorAll("button")].find((b) => b.textContent === "Allow");
    assert.ok(button(view.root, "Open"), `${role}: Open is always there`);
    if (role === "watch") {
      assert.ok(view.root.querySelector(".needs-ask") === null, "a Watch device is not shown the prompt to answer");
      continue;
    }
    // The card's code loads the first time a prompt is shown.
    await until(() => /make/.test(view.root.querySelector(".needs-ask")?.textContent ?? "") && !!allow());
    await settled(() => allow()!.click());
    await until(() => host.calls.some((c) => c.method === "requests.answer"));
    assert.equal(host.calls.find((c) => c.method === "requests.answer")!.params.id, "r1");
  }
});

test("Next waiting in Sessions shows how many wait, and is dimmed with a reason when none does", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const s = host.addSession(p.id, "Builder", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length);
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  const next = () => [...view.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent!.startsWith("Next waiting"))!;
  await until(() => !!next());
  assert.match(next().textContent!, /^Next waiting 0/);
  assert.equal(next().getAttribute("aria-disabled"), "true");
  assert.equal(next().title, "No session is waiting");
  host.setSession(s.id, { state: "waiting", waitingFor: "question" });
  await until(() => /^Next waiting 1/.test(next().textContent!));
  assert.equal(next().getAttribute("aria-disabled"), null);
  // Its key as the tool stripe's are: in its name and on hover, not in its text.
  assert.equal(next().textContent, "Next waiting 1");
  assert.equal(next().getAttribute("aria-label"), "Next waiting 1 (Alt+J)");
  assert.equal(next().title, "Next waiting 1 (Alt+J)");
});

test("Start session says why it cannot start, to a screen reader too; Start a team instead keeps the first message", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions && !!app.project);
  const view = await mount(h(App.Provider, { value: app }, h("div", {}, h(NewSession, { checkout: undefined }), h(TeamTab, {}))));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("textarea"));
  const start = () => [...view.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === "Start session")!;
  const branch = await (async () => {
    await until(() => [...view.root.querySelectorAll("label")].some((l) => l.textContent === "Branch"));
    const label = [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Branch")!;
    return view.root.querySelector<HTMLInputElement>(`[id="${label.getAttribute("for")}"]`)!;
  })();
  await settled(() => {
    branch.value = "two words";
    branch.dispatchEvent(new Event("input", { bubbles: true }));
  });
  assert.equal(start().getAttribute("aria-disabled"), "true");
  const described = start().getAttribute("aria-describedby");
  assert.ok(described && view.root.querySelector(`[id="${described}"]`)?.textContent, "the reason describes the button");
  const first = view.root.querySelector<HTMLTextAreaElement>(".new-session textarea, form textarea")!;
  await settled(() => {
    first.value = "Split the billing page into its parts";
    first.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await settled(() => button(view.root, "Start a team instead").click());
  const team = [...view.root.querySelectorAll<HTMLTextAreaElement>("textarea")].find((x) => x !== first)!;
  await until(() => team.value === "Split the billing page into its parts");
  assert.equal(app.state.teamTask, undefined, "taken once");
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "team")));
});

const session = (id: string, extra: Partial<Session>): Session =>
  ({ id, name: id, projectId: "p1", checkout: "/o", state: "idle", stateSince: "2026-12-13T10:00:00Z", ...extra }) as Session;

test("grouped by state, what needs you comes first, longest waiting first even when pinned, other pinned sessions first, and closed projects are left out", () => {
  const list = [
    session("idle", {}),
    // Pinned, but waiting keeps the order sessions started waiting in.
    session("late", { state: "waiting", stateSince: "2026-12-13T10:05:00Z", pinned: true }),
    session("early", { state: "waiting", stateSince: "2026-12-13T10:01:00Z" }),
    session("busy", { state: "working" }),
    session("pinned", { state: "working", pinned: true }),
    session("done", { state: "exited" }),
    session("unknown", { state: "unknown" }),
    session("closed", { state: "waiting", projectId: "gone" }),
  ];
  const groups = stateGroups(list, [{ id: "p1" }]);
  assert.deepEqual(
    groups.map((g) => [g.state, g.list.map((s) => s.id)]),
    [
      ["waiting", ["early", "late"]],
      ["working", ["pinned", "busy"]],
      ["idle", ["idle", "unknown"]],
      ["finished", ["done"]],
    ],
  );
});

test("the session filter matches the project's name, and a row names its project only where it adds something", () => {
  const s = session("Fix login", { checkout: "/work/orchard-fix" });
  assert.ok(sessionMatches(s, "orchard", "orchard"));
  assert.ok(!sessionMatches(s, "lemons", "orchard"));
  assert.ok(sessionMatches(s, "fix lemons", "lemons"));
  assert.equal(whereLine("orchard", "orchard-fix"), "orchard, orchard-fix");
  assert.equal(whereLine("orchard", "orchard"), "orchard");
  assert.equal(whereLine(undefined, "orchard-fix"), "orchard-fix");
});

test("Group by State lists every open project's sessions under their state, names each row's project, and is kept", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const a = host.addProject("orchard", "/work/orchard");
  const b = host.addProject("lemons", "/work/lemons");
  host.addSession(a.id, "Fix login", { state: "waiting", waitingFor: "question" });
  host.addSession(b.id, "Docs", { state: "working" });
  host.addSession(b.id, "Tests", { state: "waiting", waitingFor: "plan" });
  for (const name of ["Lint", "Release"]) host.addSession(a.id, name);
  const storage = memoryStorage();
  const app = deskController(createClient(host.connect), storage);
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) >= 5 && (app.state.projects?.length ?? 0) >= 2);
  await settled(() => app.switchProject(a.id));
  const show = async () => {
    const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
    t.after(() => view.unmount());
    await until(() => view.root.querySelectorAll(".session-row").length === 5);
    return view;
  };
  const heads = (root: Element) => [...root.querySelectorAll(".session-fold .grow")].map((x) => x.textContent);
  const view = await show();
  assert.deepEqual(heads(view.root), ["orchard", "lemons"]);
  const byState = [...view.root.querySelectorAll<HTMLButtonElement>('[aria-label="Group by"] button')].find((x) => x.textContent === "State")!;
  await settled(() => byState.click());
  assert.deepEqual(heads(view.root), ["Waiting", "Working", "Idle"]);
  const rows = [...view.root.querySelectorAll(".session-row")].map((r) => r.querySelector(".list-title")!.textContent + ": " + r.querySelectorAll(".list-line")[0]!.textContent);
  assert.deepEqual(rows.slice(0, 3), ["Fix login: orchard", "Tests: lemons", "Docs: lemons"]);
  // A state's heading does not count its waiting sessions again.
  assert.equal(view.root.querySelector(".session-group-count")!.textContent, "2");
  // Filtering by a project's name keeps that project's sessions.
  const label = [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Filter sessions")!;
  const field = window.document.getElementById(label.getAttribute("for")!) as unknown as HTMLInputElement;
  await settled(() => {
    field.value = "lemons";
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  assert.deepEqual([...view.root.querySelectorAll(".session-row .list-title")].map((x) => x.textContent), ["Tests", "Docs"]);
  view.unmount();
  const again = await show();
  assert.deepEqual(heads(again.root), ["Waiting", "Working", "Idle"], "the grouping is kept in this window");
});

test("Needs you says which project and folder each waiting session works in", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const a = host.addProject("orchard", "/work/orchard");
  const b = host.addProject("lemons", "/work/lemons");
  host.addSession(a.id, "Session 1", { state: "waiting", waitingFor: "question", checkout: "/work/orchard-wt/session-1" });
  host.addSession(b.id, "Session 1", { state: "waiting", waitingFor: "plan" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) === 2 && (app.state.projects?.length ?? 0) === 2);
  const view = await mount(h(App.Provider, { value: app }, h(NeedsYou, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".card").length === 2);
  const where = [...view.root.querySelectorAll(".card")].map((c) => c.querySelector(".needs-line")!.textContent);
  assert.deepEqual(where.sort(), ["lemons", "orchard, session-1"]);
});

test("restarting a session says what it loses: an unanswered question when it waits, the turn when it works", () => {
  assert.match(restartText({ state: "waiting" }), /^Claude is waiting for your answer\. The question goes unanswered/);
  assert.match(restartText({ state: "working" }), /^Claude is working\./);
});

test("ending a session says that the prompt queued for it is not sent: the host drops it with the session", () => {
  assert.equal(queuedLost([{ name: "a" }]), "");
  assert.equal(queuedLost([{ name: "a", queued: "go on" }]), " Its queued prompt is not sent.");
  assert.equal(queuedLost([{ name: "a", queued: "go on" }, { name: "b" }]), " The prompt queued for a is not sent.");
  assert.equal(queuedLost([{ name: "a", queued: "x" }, { name: "b", queued: "y" }]), " The prompts queued for a and b are not sent.");
});

test("the page's title starts with how many sessions wait, for a browser tab or window list", () => {
  assert.equal(titleFor(undefined), "Flockdeck");
  assert.equal(titleFor([{ state: "working" }]), "Flockdeck");
  assert.equal(titleFor([{ state: "waiting" }, { state: "idle" }, { state: "waiting" }]), "(2) Flockdeck");
  const store = createStore<{ sessions: { state: Session["state"] }[] | undefined }>({ sessions: undefined });
  const doc = { title: "Flockdeck" };
  const off = followTitle(store, doc);
  store.set({ sessions: [{ state: "waiting" }] });
  assert.equal(doc.title, "(1) Flockdeck");
  store.set({ sessions: [{ state: "idle" }] });
  assert.equal(doc.title, "Flockdeck");
  off();
  store.set({ sessions: [{ state: "waiting" }] });
  assert.equal(doc.title, "Flockdeck", "not once stopped");
  // A tab on another computer names it, so that two tabs on two machines can be told apart.
  assert.equal(titleFor([{ state: "waiting" }], "build-01"), "(1) build-01 · Flockdeck");
  assert.equal(titleFor([], "build-01"), "build-01 · Flockdeck");
});

const turns = [
  { text: "Add a Retry button" },
  { claude: true, text: "I'll read the form.", tools: ["Read"] },
  { claude: true, tools: ["Edit"], text: "" },
  { claude: true, text: "Done." },
  { text: "Thanks" },
];

test("a conversation's messages are headed where the speaker changes, with the tools Claude used", () => {
  assert.deepEqual(speakerChanges(turns), [true, true, false, false, true]);
  assert.equal(usedLine(["Read", "Edit"]), "Used Read, Edit.");
  assert.equal(usedLine(undefined), "");
});

test("Read opens an earlier conversation in a tab, a page at a time, with Resume, Fork and Export", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.earlier.push({ conversationId: "c-old", title: "Upload form", updatedAt: "2026-12-01T10:00:00Z" });
  host.turns.set("c-old", turns);
  host.pageTurns = 3;
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled(() => app.switchProject(p.id));
  const list = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => list.unmount());
  await settled(() => button(list.root, "Earlier").click());
  await until(() => !!list.root.querySelector(".earlier"));
  await settled(() => button(list.root.querySelector(".earlier")!, "Read").click());
  assert.deepEqual(app.activeTab(), { kind: "conversation", projectId: p.id, conversationId: "c-old", title: "Upload form" });

  const view = await mount(h(App.Provider, { value: app }, h(ConversationTab, { projectId: p.id, conversationId: "c-old" })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".conversation-turn").length === 3);
  assert.equal(view.root.querySelector(".page-title")!.textContent, "Upload form");
  assert.deepEqual([...view.root.querySelectorAll(".conversation-who")].map((x) => x.textContent), ["You", "Claude"]);
  assert.equal(view.root.querySelector(".conversation-tools")!.textContent, "Used Read.");
  // The next page comes when asked for, and the last leaves nothing to ask.
  await settled(() => button(view.root, "More").click());
  await until(() => view.root.querySelectorAll(".conversation-turn").length === 5);
  assert.deepEqual([...view.root.querySelectorAll(".conversation-who")].map((x) => x.textContent), ["You", "Claude", "You"]);
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "More"));
  assert.deepEqual(host.calls.filter((c) => c.method === "sessions.turns").map((c) => c.params.after), [undefined, 3]);

  await settled(() => button(view.root, "Fork").click());
  await until(() => host.calls.some((c) => c.method === "sessions.resume"));
  assert.equal(host.calls.find((c) => c.method === "sessions.resume")!.params.fork, true);
  await settled(() => button(view.root, "Resume").click());
  // Once a session holds it, the tab opens that session instead.
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Open session"));
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "Resume"));
});

test("a conversation that is not stored says so in its tab", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(ConversationTab, { projectId: p.id, conversationId: "none" })));
  t.after(() => view.unmount());
  await until(() => /not stored/.test(view.root.textContent!));
});

test("Session info's earlier conversations can be read, resumed, forked and exported", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Login");
  host.earlier.push({ conversationId: "c-old", title: "Upload form", updatedAt: "2026-12-01T10:00:00Z" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length);
  const view = await mount(h(App.Provider, { value: app }, h(SessionInfo, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("tbody tr"));
  const row = view.root.querySelector<HTMLElement>("tbody tr")!;
  assert.deepEqual([...row.querySelectorAll("button")].map((b) => b.getAttribute("aria-label")), ["Read Upload form", "Resume Upload form", "Fork Upload form", "Export Upload form"]);
  await settled(() => button(row, "Read").click());
  assert.equal(app.activeTab()?.kind, "conversation");
});

test("views at the same pace share one timer, which stops with the last of them", () => {
  const before = timersRunning();
  const a = tick(12_345, () => {});
  const b = tick(12_345, () => {});
  assert.equal(timersRunning(), before + 1);
  a();
  assert.equal(timersRunning(), before + 1);
  b();
  assert.equal(timersRunning(), before);
});

test("a waiting session's row says how long it has waited", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Builder", { state: "waiting", waitingFor: "question", stateSince: new Date(Date.now() - 4 * 60_000).toISOString() });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".list-line.is-waiting"));
  assert.equal(view.root.querySelector(".list-line.is-waiting")!.textContent, "waiting: question, 4 min ago");
});

test("Next session goes through the list in its grouped order", { timeout: 20000 }, async (t) => {
  const list = [session("a", {}), session("b", { state: "waiting" }), session("c", { state: "working" })];
  assert.deepEqual(listOrder(list, [{ id: "p1" }], "project").map((s) => s.id), ["a", "b", "c"]);
  assert.deepEqual(listOrder(list, [{ id: "p1" }], "state").map((s) => s.id), ["b", "c", "a"]);
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Idle");
  const waits = host.addSession(p.id, "Asks", { state: "waiting", waitingFor: "question" });
  const storage = memoryStorage();
  keepGrouping(storage, "state");
  const app = deskController(createClient(host.connect), storage);
  t.after(() => app.dispose());
  await until(() => app.state.sessions?.length === 2);
  await settled(() => app.switchProject(p.id));
  await settled(() => app.nextSession(1));
  assert.deepEqual(app.activeTab(), { kind: "session", sessionId: waits.id });
});

test("one waiting count: Next waiting counts a closed project's session too, and reaches it once no open one waits", { timeout: 20000 }, async (t) => {
  assert.equal(waitingCount(undefined), 0);
  assert.equal(waitingCount([{ state: "waiting" }, { state: "idle" }, { state: "waiting" }]), 2);
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Builder", { state: "working" });
  host.addSession("closed", "Elsewhere", { state: "waiting", waitingFor: "question" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.sessions?.length === 2);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => /^Next waiting 1/.test(b.textContent!)));
  await settled(() => app.nextWaiting(1));
  await until(() => host.calls.some((c) => c.method === "projects.closed") && !!app.state.toast);
  assert.match(app.state.toast!.text, /Elsewhere/);
});

test("Fold all folds every group and Unfold all opens them again", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const a = host.addProject("orchard", "/work/orchard");
  const b = host.addProject("lemons", "/work/lemons");
  for (const name of ["One", "Two", "Three"]) host.addSession(a.id, name);
  for (const name of ["Four", "Five"]) host.addSession(b.id, name);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.sessions?.length === 5 && app.state.projects?.length === 2);
  await settled(() => app.switchProject(a.id));
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".session-row").length === 5);
  await settled(() => button(view.root, "Fold all").click());
  assert.equal(view.root.querySelectorAll(".session-row").length, 0);
  assert.deepEqual([...view.root.querySelectorAll(".session-fold")].map((x) => x.getAttribute("aria-expanded")), ["false", "false"]);
  await settled(() => button(view.root, "Unfold all").click());
  assert.equal(view.root.querySelectorAll(".session-row").length, 5);
});

test("Interrupt is dimmed with a reason while Claude is not working, in the header and the menu", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Builder");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length);
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  t.after(() => view.unmount());
  const interrupt = () => button(view.root, "Interrupt");
  await until(() => !!view.root.querySelector(".session-head"));
  assert.equal(interrupt().getAttribute("aria-disabled"), "true");
  assert.equal(interrupt().title, "Claude is not working");
  assert.ok(sessionMenu(app, app.state.sessions![0]!).find((m) => m.label === "Interrupt")!.disabled);
  host.setSession(s.id, { state: "working" });
  await until(() => interrupt().getAttribute("aria-disabled") === null);
  assert.ok(!sessionMenu(app, app.state.sessions![0]!).find((m) => m.label === "Interrupt")!.disabled);
});

test("a session starting again is working in the desk's filter, counts and state groups, as on the phone", () => {
  const again = session("again", { state: "exited", resuming: true });
  assert.equal(filterOf(again), "working");
  assert.deepEqual(stateCounts([again, session("gone", { state: "exited" })]), { all: 2, waiting: 0, working: 1, finished: 1 });
  assert.deepEqual(stateGroups([again], [{ id: "p1" }]).map((g) => g.state), ["working"]);
});

test("a conversation whose first page fails offers Try again, and the desk's turns scroll from the keyboard", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.turns.set("c-old", [{ text: "Hello" }]);
  host.failing.add("sessions.turns");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(ConversationTab, { projectId: p.id, conversationId: "c-old" })));
  t.after(() => view.unmount());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Try again"));
  host.failing.delete("sessions.turns");
  await settled(() => button(view.root, "Try again").click());
  await until(() => view.root.querySelectorAll(".conversation-turn").length === 1);
  const turns = view.root.querySelector(".conversation-turns")!;
  assert.equal(turns.getAttribute("tabindex"), "0");
  assert.equal(turns.getAttribute("aria-label"), "What was said");
});

test("Start session waits for an attached image to upload, so the session starts with it", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions && !!app.project);
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("textarea"));
  const start = () => [...view.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === "Start session")!;
  // On the page before there is anything to say, so that its words are read out when they come.
  const status = [...view.root.querySelectorAll('[role="status"]')].find((e) => e.textContent === "");
  assert.ok(status, "an empty status region waits on the page");
  host.holding.add("sessions.attachImage");
  const picker = view.root.querySelector<HTMLInputElement>("input[type=file]")!;
  Object.defineProperty(picker, "files", { configurable: true, value: [new File([new Uint8Array([137, 80, 78, 71])], "shot.png", { type: "image/png" })] });
  await settled(() => picker.dispatchEvent(new Event("change", { bubbles: true })));
  await until(() => start().getAttribute("aria-disabled") === "true");
  assert.match(view.root.textContent!, /Waiting for the image to upload/);
  assert.equal(status!.textContent, "Uploading...", "and the same region says so");
  assert.ok(status!.isConnected);
  await settled(() => host.release());
  await until(() => start().getAttribute("aria-disabled") !== "true");
  await settled(() => start().click());
  await until(() => host.calls.some((c) => c.method === "sessions.start"));
  assert.deepEqual(host.calls.find((c) => c.method === "sessions.start")!.params.images, ["/tmp/images/shot.png"]);
});

test("a session stopped at its usage limit waits for you everywhere its dot says so: the Waiting group, the count and Next waiting", async () => {
  const { stateGroups, waitingCount, nextWaiting } = await import("../src/sessions/model.ts");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const limited = host.addSession(p.id, "Prunes", { state: "limited", stateSince: "2026-12-05T09:00:00Z" });
  const asking = host.addSession(p.id, "Grafts", { state: "waiting", waitingFor: "permission", stateSince: "2026-12-05T10:00:00Z" });
  host.addSession(p.id, "Waters", { state: "working" });
  const sessions = host.sessions;
  const group = stateGroups(sessions, [p]).find((g) => g.state === "waiting")!;
  assert.deepEqual(group.list.map((s) => s.name), ["Prunes", "Grafts"], "longest waiting first, and the limited one is listed");
  assert.equal(waitingCount(sessions), 2);
  assert.equal(nextWaiting(sessions, asking.id, 1)?.id, limited.id);
});

test("helpers of helpers are indented a few steps at most in the Sessions list, each saying who started it", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  let parent = host.addSession(p.id, "Lead");
  for (let i = 1; i <= 5; i++) parent = host.addSession(p.id, `Deep ${i}`, { parentId: parent.id });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".session-row").length === 6);
  const row = (name: string) => [...view.root.querySelectorAll<HTMLElement>(".session-row")].find((r) => r.querySelector(".list-title")!.textContent!.startsWith(name))!;
  assert.equal(row("Deep 5").style.paddingLeft, row("Deep 2").style.paddingLeft, "deeper rows are no further in");
  assert.notEqual(row("Deep 1").style.paddingLeft, row("Deep 2").style.paddingLeft);
  assert.match(row("Deep 5").textContent!, /started by Deep 4/);
});

test("a finished helper's tab says its answer went back and offers Review its branch, when it has a branch of its own", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const m = host.addSession(p.id, "Manager", { state: "working" });
  const own = host.addSession(p.id, "README install", { state: "idle", parentId: m.id, checkout: "/work/orchard-wt/readme" });
  const shared = host.addSession(p.id, "Typo fix", { state: "idle", parentId: m.id });
  const busy = host.addSession(p.id, "Tests", { state: "working", parentId: m.id, checkout: "/work/orchard-wt/tests" });
  const helper = (s: Session, finished: boolean) => ({ sessionId: s.id, parentId: m.id, name: s.name, state: s.state, finished, readByParent: false });
  host.team = { helpers: [helper(own, true), helper(shared, true), helper(busy, false)], pending: [] };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.sessions?.length === 4);
  app.store.set({ projects: host.projects, projectId: p.id });
  const tab = async (s: Session) => {
    const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
    t.after(() => view.unmount());
    await settled();
    return view.root;
  };
  const ownTab = await tab(own);
  await until(() => ownTab.textContent!.includes("Finished. Its answer went back to Manager."));
  await settled(() => button(ownTab, "Review its branch").click());
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "review" && x.checkout === "/work/orchard-wt/readme")));
  // In its manager's folder it has no branch of its own to review.
  const sharedTab = await tab(shared);
  await until(() => sharedTab.textContent!.includes("Finished. Its answer went back to Manager."));
  assert.ok(![...sharedTab.querySelectorAll("button")].some((b) => b.textContent === "Review its branch"));
  const busyTab = await tab(busy);
  assert.ok(!busyTab.textContent!.includes("Finished."));
});

test("after Allow in Needs you, the focus goes on to the next card's Allow, not to the page", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const a = host.addSession(p.id, "Builder", { state: "waiting", waitingFor: "permission", tool: "Bash" });
  const b = host.addSession(p.id, "Docs", { state: "waiting", waitingFor: "permission", tool: "Bash" });
  permission(host, "r1", a.id);
  permission(host, "r2", b.id);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.requests.length === 2);
  const view = await mount(h(App.Provider, { value: app }, h(NeedsYou, {})));
  t.after(() => view.unmount());
  const allowOf = (name: string) => {
    const card = [...view.root.querySelectorAll(".card")].find((c) => c.querySelector("b")?.textContent === name);
    return [...(card?.querySelectorAll<HTMLButtonElement>(".req-actions button") ?? [])].find((x) => x.textContent === "Allow");
  };
  await until(() => !!allowOf("Builder") && !!allowOf("Docs"));
  const first = [...view.root.querySelectorAll(".card b")][0]!.textContent!;
  const other = first === "Builder" ? "Docs" : "Builder";
  const next = allowOf(other)!;
  allowOf(first)!.focus();
  await settled(() => allowOf(first)!.click());
  await until(() => !allowOf(first));
  await until(() => window.document.activeElement !== window.document.body);
  const focused = () => window.document.activeElement as unknown as HTMLElement | null;
  assert.ok(focused() === next, `the focus is on ${focused()?.outerHTML.slice(0, 80)}`);
  // The answered session stops waiting, and its card goes: the focus stays.
  host.setSession(first === "Builder" ? a.id : b.id, { state: "working" });
  await until(() => view.root.querySelectorAll(".card").length === 1);
  assert.ok(focused() === next);
});

test("after Start, the focus goes to the new session's terminal once it is there, unless it was put elsewhere", { timeout: 20000 }, async (t) => {
  const { focusTerminalOf } = await import("../src/sessions/new/NewSession.tsx");
  const doc = window.document as unknown as Document;
  const focused = () => doc.activeElement as HTMLElement | null;
  const start = doc.createElement("button");
  doc.body.append(start);
  t.after(() => start.remove());
  start.focus();
  focusTerminalOf("t9");
  // The form goes, and the terminal's code loads a moment later.
  await new Promise((r) => setTimeout(r, 50));
  start.remove();
  const term = doc.createElement("div");
  term.dataset.terminal = "t9";
  term.innerHTML = '<textarea class="xterm-helper-textarea"></textarea>';
  doc.body.append(term);
  t.after(() => term.remove());
  await until(() => focused() === term.querySelector("textarea"));

  // Someone who has moved on keeps their place.
  const elsewhere = doc.createElement("input");
  doc.body.append(elsewhere);
  t.after(() => elsewhere.remove());
  focusTerminalOf("t9");
  elsewhere.focus();
  await new Promise((r) => setTimeout(r, 100));
  assert.ok(focused() === elsewhere);
});
