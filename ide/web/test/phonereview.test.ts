// The phone as used away from the desk: answering one session after another,
// text that survives the browser reloading the page, a phone on its side, and
// the page added to the home screen.
import { button, mount, settled, until, window } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage, type Storage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { PhoneShell } from "../src/phone/app/PhoneShell.tsx";
import { Branch } from "../src/phone/review/Branch.tsx";
import { Cards } from "../src/phone/cards/Cards.tsx";
import { Dialogs } from "../src/app/Overlays.tsx";
import { Controls } from "../src/phone/term/Controls.tsx";
import { FakeTerm } from "../src/phone/term/fake.ts";
import { Start } from "../src/phone/start/Start.tsx";
import { draftKey } from "../src/phone/app/draft.ts";
import { backEntry, followBack } from "../src/phone/app/back.ts";
import { createNav } from "../src/phone/app/nav.ts";
import { readWebFile, ruleOf } from "./webfiles.ts";

const ask = (host: FakeHost, id: string, sessionId: string, openedAt: string) => {
  const r = { id, sessionId, kind: "permission", toolName: "Bash", toolInput: { command: "make" }, openedAt, outcome: "open" } as const;
  host.requests.push({ ...r });
  host.emit("request.changed", { ...r });
};

test("with one session's cards answered, the phone offers the next session that is asking", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const first = host.addSession(p.id, "Fixes", { state: "waiting", waitingFor: "permission", tool: "Bash", termId: "t1", stateSince: "2026-12-05T10:00:00Z" });
  const second = host.addSession(p.id, "Docs", { state: "waiting", waitingFor: "permission", tool: "Bash", termId: "t2", stateSince: "2026-12-05T10:05:00Z" });
  ask(host, "r1", first.id, "2026-12-05T10:00:00Z");
  ask(host, "r2", second.id, "2026-12-05T10:05:00Z");
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  const row = () => view.root.querySelector<HTMLButtonElement>(`[data-focus-key="${first.id}"]`);
  await until(() => !!row() && app.state.requests.length === 2);
  await settled(() => row()!.click());
  await until(() => !!view.root.querySelector(".cards") && !!view.root.querySelector(".req-open button"));
  assert.ok(!view.root.textContent?.includes("Next:"), "nothing is offered while this session still asks");
  await settled(() => button(view.root, "Allow").click());
  await until(() => view.root.textContent?.includes("Next: Docs is asking") ?? false);
  // The likeliest next step comes first, the terminal after.
  const order = [...view.root.querySelectorAll(".cards button")].map((b) => b.textContent);
  assert.deepEqual(order.slice(-3), ["Next: Docs is asking", "Back to sessions", "Show the terminal"]);
  await settled(() => button(view.root, "Next: Docs is asking").click());
  await until(() => view.root.querySelector("h1")?.textContent === "Docs" && !!view.root.querySelector(".req-open button"));
  // With nothing else asking, the way back is all there is.
  await settled(() => button(view.root, "Allow").click());
  await until(() => !![...view.root.querySelectorAll("button")].find((b) => b.textContent === "Back to sessions"));
  assert.ok(!view.root.textContent?.includes("Next:"));
});

/** A history as a browser keeps it: entries with their state, and a popstate after each step back. */
function browserHistory() {
  const entries: unknown[] = [null];
  let at = 0;
  const heard = new Set<() => void>();
  const page = { addEventListener: (_: "popstate", l: () => void) => void heard.add(l), removeEventListener: (_: "popstate", l: () => void) => void heard.delete(l) };
  const history = {
    get state() {
      return entries[at];
    },
    pushState(data: unknown) {
      entries.splice(at + 1, Infinity, data);
      at++;
    },
    go(delta: number) {
      at = Math.max(0, at + delta);
      heard.forEach((l) => l());
    },
  };
  // The system's back gesture.
  const back = () => history.go(-1);
  return { history, page, back, length: () => at + 1 };
}

test("the system's back gesture closes the screen that is open, and the header's Back leaves no entry behind", () => {
  const nav = createNav();
  const b = browserHistory();
  const stop = followBack(nav, b.history, b.page);
  nav.set({ screen: { kind: "team" } });
  assert.equal(b.length(), 2, "an open screen has an entry");
  // Another screen over it is still one entry.
  nav.set({ screen: { kind: "session", sessionId: "s1" } });
  assert.equal(b.length(), 2);
  b.back();
  assert.equal(nav.get().screen, undefined);
  assert.equal(b.length(), 1);
  // The header's Back takes the entry away, and the popstate it causes closes nothing more.
  nav.set({ tab: "more", screen: { kind: "whatsNew" } });
  nav.set({ screen: undefined });
  assert.equal(b.length(), 1);
  assert.equal(nav.get().tab, "more");
  stop();
  nav.set({ screen: { kind: "team" } });
  assert.equal(b.length(), 1, "nothing is added once stopped");
});

test("entries nest: back closes a session's screen first, then the machine it is in, and leaving the machine takes both", () => {
  const b = browserHistory();
  const closed: string[] = [];
  const machine = backEntry(b.history, b.page, () => closed.push("machine"));
  const nav = createNav();
  machine.set(true);
  const stop = followBack(nav, b.history, b.page);
  nav.set({ screen: { kind: "team" } });
  assert.equal(b.length(), 3);
  b.back();
  assert.equal(nav.get().screen, undefined, "the screen closed");
  assert.deepEqual(closed, [], "the machine stays open");
  b.back();
  assert.deepEqual(closed, ["machine"]);
  assert.equal(b.length(), 1);
  // Choose another machine with a screen open: both entries go at once.
  machine.set(true);
  nav.set({ screen: { kind: "team" } });
  assert.equal(b.length(), 3);
  stop();
  machine.set(false);
  assert.equal(b.length(), 1);
  assert.deepEqual(closed, ["machine"], "a screen closed in the page is not closed again");
  machine.stop();
});

async function controls(t: { after(f: () => unknown): void }, storage: Storage) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "working", termId: "t1" });
  const app = new Controller(createClient(host.connect), storage);
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.sessions);
  const view = await mount(h(App.Provider, { value: app }, h(Controls, { t: new FakeTerm(), session: s, asking: false, send: async () => {}, onError: () => {} })));
  return { app, host, s, view, field: () => view.root.querySelector<HTMLTextAreaElement>(".phone-say textarea")! };
}

const typeInto = (field: HTMLTextAreaElement, value: string) =>
  settled(() => {
    field.value = value;
    field.dispatchEvent(new InputEvent("input", { bubbles: true }));
  });

test("an answer typed on a card, and a reason for denying, are still there after the page is loaded again, and go once answered", { timeout: 20000 }, async (t) => {
  const storage = memoryStorage();
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Asks", { state: "waiting", waitingFor: "question", tool: "AskUserQuestion" });
  const questions = [{ question: "Which colour?", multiSelect: false, options: [{ label: "Red", description: "" }] }];
  host.requests.push({ id: "p1", sessionId: s.id, kind: "permission", toolName: "Bash", toolInput: { command: "make" }, openedAt: "2026-12-05T09:59:00Z", outcome: "open" });
  host.requests.push({ id: "q1", sessionId: s.id, kind: "question", toolName: "AskUserQuestion", toolInput: { questions }, openedAt: "2026-12-05T10:00:00Z", outcome: "open" });
  const load = async () => {
    const app = new Controller(createClient(host.connect), storage);
    t.after(() => app.dispose());
    await until(() => app.state.conn.status === "connected" && app.state.requests.length === 2);
    const view = await mount(h(App.Provider, { value: app }, h(Cards, { session: s, onTerminal: () => {}, onBack: () => {} })));
    t.after(() => view.unmount());
    await until(() => !!view.root.querySelector(".req-own textarea"));
    return { app, view };
  };
  const before = await load();
  await typeInto(before.view.root.querySelector<HTMLTextAreaElement>(".req-own textarea")!, "Teal");
  await settled(() => {
    const reason = before.view.root.querySelector<HTMLInputElement>('input[aria-label="Reason for denying (optional)"]')!;
    reason.value = "not now";
    reason.dispatchEvent(new InputEvent("input", { bubbles: true }));
  });
  before.view.unmount();
  const again = await load();
  assert.equal(again.view.root.querySelector<HTMLTextAreaElement>(".req-own textarea")!.value, "Teal");
  assert.equal(again.view.root.querySelector<HTMLInputElement>('input[aria-label="Reason for denying (optional)"]')!.value, "not now");
  await settled(() => button(again.view.root, "Send answer").click());
  await until(() => storage.getItem(draftKey(again.app.machine, "answer.q1")) === null);
  assert.equal(storage.getItem(draftKey(again.app.machine, "reason.p1")), "not now", "the other card's is kept");
});

test("own words typed for one of several questions are still there after the page is loaded again", { timeout: 20000 }, async (t) => {
  const storage = memoryStorage();
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Asks", { state: "waiting", waitingFor: "question", tool: "AskUserQuestion" });
  const questions = [
    { question: "Which colour?", multiSelect: false, options: [{ label: "Red", description: "" }] },
    { question: "Which size?", multiSelect: false, options: [{ label: "S", description: "" }] },
  ];
  host.requests.push({ id: "q2", sessionId: s.id, kind: "question", toolName: "AskUserQuestion", toolInput: { questions }, openedAt: "2026-12-05T10:00:00Z", outcome: "open" });
  const load = async () => {
    const app = new Controller(createClient(host.connect), storage);
    t.after(() => app.dispose());
    await until(() => app.state.conn.status === "connected" && app.state.requests.length === 1);
    const view = await mount(h(App.Provider, { value: app }, h(Cards, { session: s, onTerminal: () => {}, onBack: () => {} })));
    t.after(() => view.unmount());
    await until(() => view.root.querySelectorAll(".req-questions textarea").length === 2);
    return { app, view, fields: () => [...view.root.querySelectorAll<HTMLTextAreaElement>(".req-questions textarea")] };
  };
  const before = await load();
  await typeInto(before.fields()[1]!, "Medium, please");
  before.view.unmount();
  const again = await load();
  assert.deepEqual(again.fields().map((f) => f.value), ["", "Medium, please"]);
  assert.match(storage.getItem(draftKey(again.app.machine, "answers.q2"))!, /"Which size\?":"Medium, please"/);
});

test("what is typed to Claude on the phone is still there after the page is loaded again, until it is sent", { timeout: 20000 }, async (t) => {
  const storage = memoryStorage();
  const before = await controls(t, storage);
  await typeInto(before.field(), "then run the tests");
  before.view.unmount();
  const again = await controls(t, storage);
  t.after(() => again.view.unmount());
  assert.equal(again.field().value, "then run the tests");
  await settled(() => button(again.view.root, "Queue").click());
  await until(() => again.field().value === "");
  assert.equal(storage.getItem(draftKey(again.app.machine, `session.${again.s.id}`)), null, "a sent prompt leaves no draft");
});

test("a new session's first message is kept while it is written, and goes once the session starts", { timeout: 20000 }, async (t) => {
  const storage = memoryStorage();
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.notGit = true;
  const app = new Controller(createClient(host.connect), storage);
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
  const started: string[] = [];
  const show = () => mount(h(App.Provider, { value: app }, h(Start, { onStarted: (id: string) => started.push(id) })));
  const first = await show();
  await until(() => !!first.root.querySelector("textarea"));
  await typeInto(first.root.querySelector("textarea")!, "fix the flaky test");
  first.unmount();
  const second = await show();
  t.after(() => second.unmount());
  await until(() => !!second.root.querySelector("textarea"));
  assert.equal(second.root.querySelector("textarea")!.value, "fix the flaky test");
  await settled(() => button(second.root, "Start session").click());
  await until(() => started.length === 1);
  assert.equal(host.calls.find((c) => c.method === "sessions.start")?.params.prompt, "fix the flaky test");
  assert.equal(storage.getItem(draftKey(app.machine, `start.${p.id}`)), null);
});

test("a phone on its side moves the status line into the header's row and keeps the tab bar a finger high", () => {
  const css = readWebFile("src/phone/app/phone.css").replace(/\/\*[\s\S]*?\*\//g, "");
  const at = css.indexOf("@media (orientation: landscape)");
  assert.ok(at >= 0, "phone.css has rules for a phone on its side");
  const side = css.slice(at);
  assert.match(side, /--phone-tab-height: 44px/);
  assert.match(side, /\.phone-status \{[^}]*position: absolute/);
  assert.match(side, /\.phone-head \{[^}]*padding-right/);
  // The insets still apply: the notch is at a side now.
  assert.match(ruleOf("src/phone/app/phone.css", ".phone"), /safe-area-inset-left/);
});

test("at 320 px an earlier conversation's long title wraps, and its buttons go below it", () => {
  assert.match(ruleOf("src/phone/start/start.css", ".phone-earlier"), /flex-wrap: wrap/);
  const title = ruleOf("src/phone/start/start.css", ".phone-earlier > span:first-child");
  assert.match(title, /min-width: 0/);
  assert.match(title, /overflow-wrap: anywhere/);
});

test("added to the home screen, the page has icons the phone can shape and that fill their square", () => {
  const manifest = JSON.parse(readWebFile("public/manifest.webmanifest")) as { id: string; scope: string; icons: { src: string; sizes: string; purpose: string }[] };
  assert.equal(manifest.id, "/");
  assert.equal(manifest.scope, "/");
  const maskable = manifest.icons.find((i) => i.purpose === "maskable");
  assert.ok(maskable && maskable.sizes === "512x512", "Android has an icon it can crop to its own shape");
  // A PNG's colour type is byte 25 of the file: 2 is RGB, with no transparency.
  // iOS fills a transparent corner with black, and Android's mask shows it.
  const html = readWebFile("index.html");
  const touch = /rel="apple-touch-icon" href="\/([^"]+)"/.exec(html)![1]!;
  for (const file of [maskable.src.slice(1), touch]) assert.equal(readFileSync(`public/${file}`)[25], 2, `${file} is opaque`);
  // The dark page runs under the status bar, as phone.css pads for.
  assert.match(html, /apple-mobile-web-app-status-bar-style" content="black-translucent"/);
});

test("a long diff on the phone is read with the page's scroll: lines wrap, no box scrolls inside, and its file's row stays on top", async () => {
  const { readFileSync } = await import("node:fs");
  const { join } = await import("node:path");
  const css = readFileSync(join(process.cwd(), "src", "phone", "review", "review.css"), "utf8");
  const rule = (selector: string) => css.match(new RegExp(`(?:^|\\n)${selector.replace(".", "\\.")} \\{([^}]*)\\}`))?.[1] ?? "";
  const diff = rule(".phone-diff");
  assert.match(diff, /white-space: pre-wrap/);
  assert.doesNotMatch(diff, /max-height|overflow: auto/);
  assert.match(rule("div.phone-change"), /position: sticky/);
});

test("under an open diff on the phone, buttons go to the next and previous change and file, and say where they landed", { timeout: 20000 }, async (t) => {
  const { Review } = await import("../src/phone/review/Review.tsx");
  const { Announcer } = await import("../src/app/announce.tsx");
  const { deskController } = await import("./deskapp.ts");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "x\n", "b.ts": "y\n" });
  host.changes.set(p.id, [{ path: "a.ts", index: " ", worktree: "M", conflict: false }, { path: "b.ts", index: " ", worktree: "M", conflict: false }]);
  host.diffs.set("a.ts", "@@ -1 +1 @@\n-a\n+b\n@@ -9 +9 @@\n-c\n+d\n");
  host.diffs.set("b.ts", "@@ -1 +1 @@\n-e\n+f\n");
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Review, { onOpen: () => {} })));
  const announcer = await mount(h(Announcer, {}));
  t.after(() => (view.unmount(), announcer.unmount()));
  const said = (text: string) => until(() => announcer.root.textContent === text);
  await until(() => !!view.root.querySelector("[aria-expanded]"));
  await settled(() => (view.root.querySelector("[aria-expanded]") as HTMLButtonElement).click());
  await until(() => view.root.querySelectorAll(".phone-diff [data-hunk]").length === 2);
  const hunks = [...view.root.querySelectorAll(".phone-diff [data-hunk]")];
  await settled(() => button(view.root, "Next change").click());
  assert.equal(window.document.activeElement, hunks[0]);
  await said("Change 1 of 2, in a.ts.");
  await settled(() => button(view.root, "Next change").click());
  assert.equal(window.document.activeElement, hunks[1]);
  await said("Change 2 of 2, in a.ts.");
  await settled(() => button(view.root, "Next change").click());
  await said("This is the last change.");
  await settled(() => button(view.root, "Next file").click());
  await said("File 2 of 2: b.ts.");
  await until(() => view.root.querySelector("[aria-expanded=true]")?.textContent?.includes("b.ts") === true);
});

test("a merge from a session's branch on the phone that stops on conflicts opens each file there, and comes back", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> fix\n" });
  host.worktrees.push({ path: "/work/fix", branch: "fix", ahead: 1, made: true });
  host.merge = { ...host.merge, branch: "fix" };
  host.stopOn = ["a.txt"];
  const s = host.addSession(p.id, "Fixer", { checkout: "/work/fix", state: "idle" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length && !!app.state.projectId);
  const props = { session: app.state.sessions!.find((x) => x.id === s.id)!, at: "/work/fix", set: [], onBranch: () => {}, review: () => {}, reviewDiff: () => {}, onBack: () => {} };
  const view = await mount(h(App.Provider, { value: app }, [h(Branch, props), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Merge into main"));
  await settled(() => button(view.root, "Merge...").click());
  await settled(() => button(view.root, "Merge").click());
  const back = () => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Back to the branch");
  // The first conflicting file opens over the branch.
  await until(() => back() && /a\.txt changed on both sides/.test(view.root.textContent!));
  await settled(() => button(view.root, "Back to the branch").click());
  // Back on the branch, the card lists it, with Abort merge.
  await until(() => !!view.root.querySelector(".merge-conflicts"));
  assert.ok([...view.root.querySelectorAll("button")].some((b) => b.textContent === "Abort merge..."));
  await settled(() => view.root.querySelector<HTMLButtonElement>('.merge-conflicts button[aria-label="Open a.txt"]')!.click());
  await until(back);
});
