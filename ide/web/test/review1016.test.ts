// Fixes from the review of next9: Back to Earlier on the phone, sessions
// starting again counted as working, waiting order, a first page that fails,
// the conversation's scroller, and the repositories of a worktree set.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { useState } from "preact/hooks";
import { App } from "../src/app/ctx.ts";
import { Controller } from "../src/app/controller.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { createNav } from "../src/phone/app/nav.ts";
import { PhoneNav } from "../src/phone/app/navContext.ts";
import { Start } from "../src/phone/start/Start.tsx";
import { ConversationTab } from "../src/sessions/Conversation.tsx";
import { filterOf, stateCounts, stateGroups } from "../src/sessions/model.ts";
import { useSetChoice, type RepoChoice, type SetChoice } from "../src/repos/RepoChoice.tsx";
import type { Session } from "../../proto/ts/proto.ts";
import { button, mount, settled, until, window } from "./dom.ts";

const session = (id: string, extra: Partial<Session>): Session =>
  ({ id, name: id, projectId: "p1", checkout: "/o", state: "idle", stateSince: "2026-12-13T10:00:00Z", ...extra }) as Session;

test("a session starting again is working in the desk's filter, counts and state groups, as on the phone", () => {
  const again = session("again", { state: "exited", resuming: true });
  assert.equal(filterOf(again), "working");
  assert.deepEqual(stateCounts([again, session("gone", { state: "exited" })]), { all: 2, waiting: 0, working: 1, finished: 1 });
  assert.deepEqual(stateGroups([again], [{ id: "p1" }]).map((g) => g.state), ["working"]);
});

test("waiting sessions are in the order they started waiting, pinned or not, as Next waiting goes", () => {
  const list = [
    session("late", { state: "waiting", stateSince: "2026-12-13T10:05:00Z", pinned: true }),
    session("early", { state: "waiting", stateSince: "2026-12-13T10:01:00Z" }),
  ];
  assert.deepEqual(stateGroups(list, [{ id: "p1" }])[0]!.list.map((s) => s.id), ["early", "late"]);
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

test("a repository ticked for a worktree set and then chosen as the session's own is unticked for good", async (t) => {
  let set: SetChoice | undefined;
  let choose: (repo: string) => void = () => {};
  const repos = [
    { path: "api", branch: "main" },
    { path: "web", branch: "main" },
    { path: "docs", branch: "main" },
  ];
  const Probe = () => {
    const [repo, setRepo] = useState("api");
    choose = setRepo;
    const choice: RepoChoice = { repos, repo, pick: setRepo };
    set = useSetChoice(choice);
    return null;
  };
  const view = await mount(h(Probe, {}));
  t.after(() => view.unmount());
  await settled(() => set!.tick("web", true));
  assert.deepEqual(set!.also, ["web"]);
  await settled(() => choose("web"));
  await settled(() => choose("api"));
  assert.deepEqual(set!.also, [], "web stays unticked once it was the chosen one");
});
