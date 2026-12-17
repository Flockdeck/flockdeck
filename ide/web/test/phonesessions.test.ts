// The phone brought up to the desk's Sessions: an earlier conversation read a
// page at a time, by an owner only, and rows that name their project when
// several projects are listed together.
import { button, mount, settled, until, window } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { createNav } from "../src/phone/app/nav.ts";
import { PhoneNav } from "../src/phone/app/navContext.ts";
import { Roster } from "../src/phone/sessions/Roster.tsx";
import { cardLine } from "../src/phone/sessions/groups.ts";
import { Start } from "../src/phone/start/Start.tsx";
import { Reader } from "../src/phone/start/Reader.tsx";
import type { Session } from "../../proto/ts/proto.ts";

const turns = [{ text: "Add a Retry button" }, { claude: true, text: "I'll read the form.", tools: ["Read"] }, { text: "Thanks" }];

function phone(t: { after(f: () => unknown): void }, host: FakeHost) {
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  return app;
}

test("a row names its project when several are listed together, and not when one is picked or the line is the project", () => {
  const s = { id: "s1", name: "Session 1", state: "waiting", waitingFor: "question", projectId: "p1", checkout: "/o", stateSince: "", background: 0 } as unknown as Session;
  assert.equal(cardLine(s, "orchard", [], true), "orchard: asked a question");
  assert.equal(cardLine(s, "orchard", [], false), "asked a question");
  assert.equal(cardLine({ ...s, state: "idle" }, "orchard", [], true), "orchard");
});

test("the phone's list names each waiting session's project, with how long it has waited", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const a = host.addProject("orchard", "/work/orchard");
  const b = host.addProject("lemons", "/work/lemons");
  const since = new Date(Date.now() - 4 * 60_000).toISOString();
  host.addSession(a.id, "Session 1", { state: "waiting", waitingFor: "question", stateSince: since });
  host.addSession(b.id, "Session 1", { state: "working", tool: "Bash" });
  const app = phone(t, host);
  await until(() => app.state.sessions?.length === 2 && app.state.projects?.length === 2);
  const view = await mount(h(App.Provider, { value: app }, h(Roster, { onOpen: () => {}, onBranch: () => {}, onStart: () => {}, onTeam: () => {} })));
  t.after(() => view.unmount());
  const lines = () => [...view.root.querySelectorAll(".phone-row-pair .phone-row .phone-row-text .muted")].map((x) => x.textContent);
  await until(() => lines().length === 2);
  assert.deepEqual(lines(), ["orchard: asked a question, 4 min ago", "lemons: Bash"]);
  await settled(() => button(view.root, "lemons").click());
  assert.deepEqual(lines(), ["Bash"], "one project picked: its name is the filter's");
});

test("Read in the phone's Earlier opens the conversation over the list", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  host.earlier.push({ conversationId: "c-old", title: "Upload form", updatedAt: "2026-12-01T10:00:00Z" });
  const app = phone(t, host);
  await until(() => !!app.state.projectId);
  const nav = createNav();
  const view = await mount(h(App.Provider, { value: app }, h(PhoneNav.Provider, { value: nav }, h(Start, { onStarted: () => {} }))));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Earlier").click());
  await until(() => !!view.root.querySelector(".phone-earlier"));
  await settled(() => button(view.root.querySelector(".phone-earlier")!, "Read").click());
  assert.deepEqual(nav.get().screen, { kind: "conversation", projectId: app.state.projectId, conversationId: "c-old", title: "Upload form" });
});

test("the phone reads a conversation a page at a time, and Resume opens the session it starts", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.earlier.push({ conversationId: "c-old", title: "Upload form", updatedAt: "2026-12-01T10:00:00Z" });
  host.turns.set("c-old", turns);
  host.pageTurns = 2;
  const app = phone(t, host);
  await until(() => !!app.state.projectId);
  const started: string[] = [];
  let back = 0;
  const view = await mount(h(App.Provider, { value: app }, h(Reader, { projectId: p.id, conversationId: "c-old", onStarted: (id) => started.push(id), onBack: () => back++ })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".conversation-turn").length === 2);
  assert.ok(view.root.querySelector(".phone-page.conversation"));
  await settled(() => button(view.root, "More").click());
  await until(() => view.root.querySelectorAll(".conversation-turn").length === 3);
  await settled(() => button(view.root, "Resume").click());
  await until(() => started.length === 1);
  assert.equal(app.state.sessions?.find((s) => s.id === started[0])?.conversationId, "c-old");
  await settled(() => button(view.root, "Back to Earlier").click());
  assert.equal(back, 1);
});

test("a Watch device is not shown a conversation, and nothing of it is read", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.role = "watch";
  const p = host.addProject("orchard", "/work/orchard");
  host.turns.set("c-old", turns);
  const app = phone(t, host);
  await until(() => app.state.conn.status === "connected" && app.watchOnly);
  const view = await mount(h(App.Provider, { value: app }, h(Reader, { projectId: p.id, conversationId: "c-old", onStarted: () => {}, onBack: () => {} })));
  t.after(() => view.unmount());
  await settled();
  assert.ok(!view.root.querySelector(".conversation-turn"));
  assert.ok(!host.calls.some((c) => c.method === "sessions.turns"));
});

test("Back from a conversation read on the phone returns to Earlier, on the row it was read from", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  host.earlier.push({ conversationId: "c-a", title: "First", updatedAt: "2026-12-01T10:00:00Z" }, { conversationId: "c-b", title: "Second", updatedAt: "2026-12-02T10:00:00Z" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => !!app.state.projectId);
  const nav = createNav();
  const show = () => mount(h(App.Provider, { value: app }, h(PhoneNav.Provider, { value: nav }, h(Start, { onStarted: () => {} }))));
  const first = await show();
  await settled(() => button(first.root, "Earlier").click());
  await until(() => first.root.querySelectorAll(".phone-earlier").length === 2);
  await settled(() => button(first.root.querySelectorAll<HTMLElement>(".phone-earlier")[1]!, "Read").click());
  assert.equal(nav.get().screen?.kind, "conversation");
  // The reader replaces Start, then Back closes it.
  first.unmount();
  nav.set({ screen: undefined });
  const again = await show();
  t.after(() => again.unmount());
  await until(() => again.root.querySelectorAll(".phone-earlier").length === 2);
  assert.equal(button(again.root, "Earlier").getAttribute("aria-pressed"), "true");
  await until(() => window.document.activeElement?.getAttribute("aria-label") === "Read Second");
});

test("with many sessions the phone's list offers Find a session, which narrows the rows and says how many are shown", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  for (let i = 1; i <= 20; i++) host.addSession(p.id, i === 13 ? "Fix the login form" : `Session ${i}`, { state: "idle" });
  const app = phone(t, host);
  await until(() => app.state.sessions?.length === 20);
  const view = await mount(h(App.Provider, { value: app }, h(Roster, { onOpen: () => {}, onBranch: () => {}, onStart: () => {}, onTeam: () => {} })));
  t.after(() => view.unmount());
  const rows = () => [...view.root.querySelectorAll(".phone-row-pair .phone-row b")].map((b) => b.textContent);
  await until(() => rows().length === 20);
  const label = [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Find a session")!;
  const field = view.root.querySelector<HTMLInputElement>(`[id="${label.htmlFor}"]`)!;
  const region = view.root.querySelector(".phone-find [role=status]")!;
  assert.equal(region.textContent, "");
  const type = (v: string) => settled(() => ((field.value = v), field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event)));
  await type("login");
  assert.deepEqual(rows(), ["Fix the login form"]);
  assert.equal(region.textContent, "1 session shown.");
  await type("nothing like it");
  assert.deepEqual(rows(), []);
  assert.equal(region.textContent, "No sessions match.");
});

test("a conversation read from a search reads on to the first message that says it, marks the words and takes the focus there", { timeout: 20000 }, async (t) => {
  const { firstSaying } = await import("../src/sessions/Conversation.tsx");
  assert.equal(firstSaying([{ text: "one" }, { text: "Two RETRIES" }, { text: "retries" }], "retries"), 1, "case aside, the first");
  assert.equal(firstSaying([{ text: "one" }], "two"), -1);
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.earlier.push({ conversationId: "c-old", title: "Upload form", updatedAt: "2026-12-01T10:00:00Z" });
  host.turns.set("c-old", [...turns, { claude: true, text: "Done." }, { text: "Now make the Retry button wait 2 s" }, { text: "Thanks again" }, { claude: true, text: "Done again." }, { text: "Bye" }]);
  host.pageTurns = 2;
  const app = phone(t, host);
  await until(() => !!app.state.projectId);
  const view = await mount(h(App.Provider, { value: app }, h(Reader, { projectId: p.id, conversationId: "c-old", find: "button WAIT", onStarted: () => {}, onBack: () => {} })));
  t.after(() => view.unmount());
  // The fifth message is on the third page: the pages before it are read on their own.
  await until(() => !!view.root.querySelector(".conversation-turn.is-found"));
  const found = view.root.querySelector<HTMLElement>(".conversation-turn.is-found")!;
  assert.equal(found.querySelector("mark")?.textContent, "button wait");
  assert.ok(document.activeElement === found, "the focus is on it");
  await new Promise((r) => setTimeout(r, 100));
  await settled();
  assert.equal(view.root.querySelectorAll(".conversation-turn").length, 6, "and reading stops there, before the fourth page");

  // Words no message says are said to be missing once every page is read.
  const none = await mount(h(App.Provider, { value: app }, h(Reader, { projectId: p.id, conversationId: "c-old", find: "nowhere", onStarted: () => {}, onBack: () => {} })));
  t.after(() => none.unmount());
  await until(() => none.root.textContent!.includes('No message here says "nowhere".'));
  assert.equal(none.root.querySelectorAll(".conversation-turn").length, 8);
});

test("Read from a search, on the phone and the desk, opens the conversation with the words searched for", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  host.earlier.push({ conversationId: "c-old", title: "Upload form", updatedAt: "2026-12-01T10:00:00Z" });
  host.transcripts.set("c-old", "You: Add a Retry button");
  const app = phone(t, host);
  await until(() => !!app.state.projectId);
  const nav = createNav();
  const view = await mount(h(App.Provider, { value: app }, h(PhoneNav.Provider, { value: nav }, h(Start, { onStarted: () => {} }))));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Earlier").click());
  const field = view.root.querySelector<HTMLInputElement>("input")!;
  await settled(() => ((field.value = " retry "), field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event)));
  await until(() => !!view.root.querySelector(".phone-earlier-snippet"));
  await settled(() => button(view.root.querySelector(".phone-earlier")!, "Read").click());
  assert.deepEqual(nav.get().screen, { kind: "conversation", projectId: app.state.projectId, conversationId: "c-old", title: "Upload form", find: "retry" });

  const { readConversation } = await import("../src/sessions/actions.ts");
  const opened: unknown[] = [];
  readConversation({ open: (tab) => opened.push(tab) }, "p", { conversationId: "c-old", title: "Upload form" }, "retry");
  readConversation({ open: (tab) => opened.push(tab) }, "p", { conversationId: "c-old", title: "Upload form" });
  assert.deepEqual(opened, [
    { kind: "conversation", projectId: "p", conversationId: "c-old", title: "Upload form", find: "retry" },
    { kind: "conversation", projectId: "p", conversationId: "c-old", title: "Upload form" },
  ]);
});

test("Find in the phone's session terminal that finds nothing offers the whole conversation, and not on a Watch device", { timeout: 20000 }, async (t) => {
  const { Find } = await import("../src/phone/term/Find.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Upload form");
  const app = phone(t, host);
  await until(() => !!app.state.sessions?.length);
  let told: (i: number, n: number) => void = () => {};
  const term = { find: () => {}, onMatches: (l: (i: number, n: number) => void) => ((told = l), () => {}) };
  const opened: string[] = [];
  const view = await mount(h(App.Provider, { value: app }, h(Find, { t: term, onClose: () => {}, session: app.state.sessions![0]!, open: (f: string) => void opened.push(f) })));
  t.after(() => view.unmount());
  const field = view.root.querySelector<HTMLInputElement>("input")!;
  await settled(() => ((field.value = "retry"), field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event)));
  await settled(() => told(-1, 0));
  await settled(() => button(view.root, "Search the whole conversation").click());
  assert.deepEqual(opened, ["retry"]);
  // A Watch device cannot read a conversation, so is not offered it.
  const conn = app.state.conn;
  assert.ok(conn.status === "connected");
  await settled(() => app.store.set({ conn: { ...conn, hello: { ...conn.hello, role: "watch" } } }));
  assert.ok(app.watchOnly);
  await settled(() => ((field.value = "retry again"), field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event)));
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "Search the whole conversation"));
});
