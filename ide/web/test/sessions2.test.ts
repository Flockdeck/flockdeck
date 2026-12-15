// What a user of several sessions has to find, order and drive them: pins,
// keys to switch, what each changed, prompts queued for later, and the
// transcripts to search and export.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { SessionsTool } from "../src/sessions/Sessions.tsx";
import { sessionMenu } from "../src/sessions/actions.ts";
import { Roster } from "../src/phone/sessions/Roster.tsx";
import { Start } from "../src/phone/start/Start.tsx";
import { actionFor, type Key } from "../src/app/shortcuts.ts";
import { SessionBranch, SessionTab } from "../src/sessions/SessionTab.tsx";
import { QueueForm, QueuedLine } from "../src/sessions/Queue.tsx";
import { button, mount, settled, until } from "./dom.ts";
import { NeedsYou } from "../src/sessions/Sessions.tsx";
import { NewSession } from "../src/sessions/new/NewSession.tsx";
import { TeamTab } from "../src/team/TeamTab.tsx";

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
  assert.equal(view.root.querySelector(".queue-form"), null);
  await settled(() => sessionMenu(app, app.state.sessions![0]!).find((m) => m.label === "Queue prompt...")!.run());
  assert.ok(view.root.querySelector(".queue-form"), "the form opens");
  await settled(() => button(view.root.querySelector(".queue-form")!, "Cancel").click());
  assert.equal(view.root.querySelector(".queue-form"), null);
  assert.equal(app.state.queueing, undefined);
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
      assert.equal(view.root.querySelector(".needs-ask"), null, "a Watch device is not shown the prompt to answer");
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
