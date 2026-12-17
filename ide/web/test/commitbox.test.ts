// The commit box: amending the last commit, and the messages used before.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { ChangesTool } from "../src/changes/Changes.tsx";
import { keptMessages, maxKeptMessage, recentByFirstLine, recentMessages, rememberMessage } from "../src/changes/messages.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { commitBlocked, noChangesText } from "../src/changes/git.ts";
import type { Session, StatusResult } from "../../proto/ts/proto.ts";
import { fakeDesk } from "./fakedesk.ts";
import { deskController } from "./deskapp.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { subjectFits, subjectHint } from "../src/changes/SubjectHint.tsx";
import { recentWrite, writersText } from "../src/changes/Writers.tsx";
import { button, mount, settled, until, window, isOff } from "./dom.ts";
import { said } from "../src/app/spoken.ts";
import { measure, measureAsync } from "./renders.ts";

const change = { path: "a.txt", index: ".", worktree: "M", conflict: false };

test("the menu offers one message for each first line, the newest", () => {
  assert.deepEqual(recentByFirstLine(["Fix\n\nnew", "Other", "Fix\n\nold"]), [
    ["Fix", "Fix\n\nnew"],
    ["Other", "Other"],
  ]);
});

test("Commit waits for a checked file and a message, except where the operation commits what is staged", () => {
  const status = (more: Partial<StatusResult>): StatusResult => ({ checkout: { path: "/o", branch: "main", projectId: "p", dirty: true, ahead: 0, behind: 0 }, head: "c1", changes: [], ...more });
  const cases: [string, StatusResult, { checked: number; amending: boolean; message: string }, string | undefined][] = [
    ["a checked file and a message", status({ changes: [change] }), { checked: 1, amending: false, message: "m" }, undefined],
    ["no file checked", status({ changes: [change] }), { checked: 0, amending: false, message: "m" }, "No file is checked"],
    ["no message", status({ changes: [change] }), { checked: 1, amending: false, message: " " }, "Write a commit message"],
    ["an amend of the message alone", status({}), { checked: 0, amending: true, message: "m" }, undefined],
    ["a merge resolved to our side", status({ merging: true }), { checked: 0, amending: false, message: "m" }, undefined],
    ["a cherry-pick resolved to our side", status({ operation: "cherry-pick" }), { checked: 0, amending: false, message: "m" }, undefined],
    ["a merge with an unchecked file left", status({ merging: true, changes: [change] }), { checked: 0, amending: false, message: "m" }, "No file is checked"],
    ["a rebase", status({ operation: "rebase", changes: [change] }), { checked: 1, amending: false, message: "m" }, "Continue the rebase instead"],
  ];
  for (const [name, s, o, want] of cases) assert.equal(commitBlocked(s, o), want, name);
});

test("with no changes the list names the branch, or says only that on a detached HEAD", () => {
  assert.equal(noChangesText("main"), "No changes in main");
  assert.equal(noChangesText(""), "No changes");
});

test("a message used again moves to the top, and only the newest are kept, for each project", () => {
  const s = memoryStorage();
  rememberMessage(s, "p", "one");
  rememberMessage(s, "p", "two\n\nbody");
  rememberMessage(s, "p", " one ");
  rememberMessage(s, "p", "  ");
  assert.deepEqual(recentMessages(s, "p"), ["one", "two\n\nbody"]);
  assert.deepEqual(recentMessages(s, "q"), []);
  for (let i = 0; i < keptMessages + 5; i++) rememberMessage(s, "p", "m" + i);
  assert.equal(recentMessages(s, "p").length, keptMessages);
  assert.equal(recentMessages(s, "p")[0], "m" + (keptMessages + 4));
});

test("Amend fills in the last message, warns when it was pushed, and replaces that commit", { timeout: 20000 }, async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  x.host.changes.set(x.p.id, [change]);
  await x.app.refreshStatus();
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  const box = () => view.root.querySelector<HTMLTextAreaElement>("textarea")!;
  const amendBox = () => [...view.root.querySelectorAll<HTMLInputElement>("input[type=checkbox]")].find((i) => i.parentElement?.textContent === "Amend last commit")!;

  await settled(() => amendBox().click());
  assert.equal(box().value, "first\n\nwith a body");
  assert.match(view.root.textContent ?? "", /Replaces "first", which is already on origin\/main\. A plain push is then refused there; Push\.\.\. offers to replace it with force with lease\./);
  // Said into a live region that was there before it, so a screen reader reads it.
  assert.match(view.root.querySelector(".commit [role=status]")?.textContent ?? "", /^Replaces "first", which is already on origin\/main\./);
  // With no file checked, an amend changes only the message.
  for (const c of view.root.querySelectorAll<HTMLInputElement>(".change input[type=checkbox]")) await settled(() => c.click());
  const amendButton = button(view.root, "Amend");
  assert.ok(!isOff(amendButton));
  await settled(() => amendButton.click());
  const call = x.host.calls.filter((c) => c.method === "vcs.commit").at(-1)!.params as { amend?: boolean; expectedHead?: string; paths: string[]; message: string };
  assert.deepEqual([call.amend, call.expectedHead, call.paths, call.message], [true, "1111111", [], "first\n\nwith a body"]);
  assert.equal(x.app.state.amending, undefined, "Amend turns off once it is done");
  assert.equal(box().value, "");

  // Turning it off takes back the message it filled in, and keeps one that was written.
  await settled(() => amendBox().click());
  assert.doesNotMatch(view.root.textContent ?? "", /already on/, "the amended commit is not pushed");
  await settled(() => amendBox().click());
  assert.equal(box().value, "");
  x.app.store.set({ commitMessage: "mine" });
  await settled(() => amendBox().click());
  assert.equal(box().value, "mine");
});

test("a commit and a push tell a screen reader they are done, as the box and the counts change under the focus", async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  x.host.changes.set(x.p.id, [change, { path: "b.txt", index: ".", worktree: "M", conflict: false }]);
  await x.app.refreshStatus();
  x.app.store.set({ commitMessage: "Fix the parser" });
  await x.app.commit(x.host.changes.get(x.p.id)!);
  await until(() => said.get().text === "Committed 2 files.");
  await x.app.git("push");
  await until(() => said.get().text === "Pushed.");
  // A pull that stops for conflicts says that in a notice, not that it pulled.
  said.set({ text: "" });
  x.host.stopOn = ["a.txt"];
  await x.app.git("pull", { mode: "merge" });
  assert.equal(x.app.state.toast?.text, "The pull stopped with 1 conflict to resolve.");
  await new Promise((r) => setTimeout(r, 150));
  assert.equal(said.get().text, "");
  // One that fails says nothing of the kind: its error is shown, as an alert.
  said.set({ text: "" });
  x.host.failing.add("vcs.push");
  await x.app.git("push");
  assert.ok(x.app.state.gitError, "the failure is shown");
  await new Promise((r) => setTimeout(r, 150));
  assert.equal(said.get().text, "");
});

test("an amend after the branch moved says so and commits nothing", async () => {
  const x = await fakeDesk();
  await x.app.refreshStatus();
  await x.app.amend(true);
  x.host.head = "2222222";
  await x.app.commit([]);
  assert.match(x.app.state.gitError ?? "", /Turn Amend off and on/);
  x.done();
});

test("Revert on a checked file's menu offers all the checked files, and reverts them in one call", { timeout: 20000 }, async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  x.host.changes.set(x.p.id, [change, { path: "new.txt", from: "old.txt", index: "R", worktree: ".", conflict: false }]);
  await x.app.refreshStatus();
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  const row = view.root.querySelector(".change")!;
  await settled(() => row.dispatchEvent(new window.MouseEvent("contextmenu", { bubbles: true, cancelable: true }) as unknown as Event));
  const item = [...view.root.querySelectorAll<HTMLElement>("[role=menuitem]")].find((i) => i.querySelector("span")?.textContent === "Revert 2 checked files...");
  assert.ok(item);
  await settled(() => item.click());
  const d = x.app.state.dialog;
  assert.ok(d?.kind === "confirm" && d.title === "Revert 2 files?");
  await settled(() => d.run());
  const call = x.host.calls.filter((c) => c.method === "vcs.revert").at(-1)?.params as { paths: string[] };
  assert.deepEqual(call.paths, ["a.txt", "old.txt", "new.txt"]);
});

test("Recent messages puts a message used before back in the box", { timeout: 20000 }, async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  x.host.changes.set(x.p.id, [change]);
  await x.app.refreshStatus();
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  assert.ok(isOff(button(view.root, "Recent messages")), "nothing to offer yet");
  await settled(() => x.app.store.set({ commitMessage: "Fix the parser\n\nIt dropped tabs." }));
  await settled(() => button(view.root, "Commit 1").click());
  await settled(() => button(view.root, "Recent messages").click());
  const item = [...view.root.querySelectorAll<HTMLElement>("[role=menuitem]")].find((i) => i.querySelector("span")?.textContent === "Fix the parser");
  assert.ok(item, "the menu names a message by its first line");
  await settled(() => item.click());
  assert.equal(x.app.state.commitMessage, "Fix the parser\n\nIt dropped tabs.");
  assert.ok(document.activeElement === view.root.querySelector(".commit textarea"), "the focus goes to the message");
});

test("stored messages give at most the kept number, of a sane length, and damaged storage gives none", () => {
  const storage = memoryStorage();
  storage.setItem("flockdeck.commitMessages.p", JSON.stringify(["x".repeat(maxKeptMessage + 1), "", 3, ...Array.from({ length: 1000 }, (_, i) => `m${i}`)]));
  const got = recentMessages(storage, "p");
  assert.equal(got.length, keptMessages);
  assert.equal(got[0], "m0");
  rememberMessage(storage, "p", "y".repeat(maxKeptMessage + 1));
  assert.equal(recentMessages(storage, "p")[0], "m0");
  storage.setItem("flockdeck.commitMessages.p", "{");
  assert.deepEqual(recentMessages(storage, "p"), []);
  assert.deepEqual(recentMessages(storage, "q"), []);
});

test("typing a commit message with 2000 changed files draws none of their rows, and a status read that keeps them draws none", { timeout: 60000 }, async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  x.host.changes.set(x.p.id, Array.from({ length: 2000 }, (_, i) => ({ path: `src/f${i}.ts`, index: ".", worktree: "M", conflict: false })));
  x.host.addSession(x.p.id, "Fixes", { filesTouched: ["src/f1.ts"] });
  await x.app.refreshStatus();
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  const box = view.root.querySelector<HTMLTextAreaElement>(".commit textarea")!;
  const typing = await measure("20 keys in the commit message with 2000 changes", 20, (i) => {
    box.value = "x".repeat(i + 1);
    box.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  // Before, each key drew each row's checkbox and buttons: 80,000 renders.
  assert.ok(!typing.by.has("ChangeRow"), `typing drew ${typing.by.get("ChangeRow")} rows`);
  assert.ok((typing.by.get("Checkbox") ?? 0) <= 20, "only Amend's checkbox is drawn again");
  const read = await measureAsync("a status read that changes nothing", () => x.app.refreshStatus());
  assert.ok(read.get("ChangesTool"), "the status was read and shown");
  assert.ok(!read.has("ChangeRow"), `a status read drew ${read.get("ChangeRow")} rows`);
});

test("the message box names the key that commits, and Amend says why it is off with nothing committed", { timeout: 20000 }, async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  x.host.head = "";
  x.host.changes.set(x.p.id, [change]);
  await x.app.refreshStatus();
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  await settled();
  const box = view.root.querySelector<HTMLTextAreaElement>('textarea[aria-label="Commit message"]')!;
  assert.equal(box.placeholder, "Commit message (Ctrl+Enter commits)");
  assert.equal(box.getAttribute("aria-keyshortcuts"), "Control+Enter");
  const amend = [...view.root.querySelectorAll<HTMLLabelElement>("label.check")].find((l) => l.textContent === "Amend last commit")!;
  assert.equal(amend.title, "Nothing is committed yet");
  assert.ok(isOff(amend.querySelector("input")!));
});

test("Recent messages has a filter that narrows the messages, and Enter in it takes the first left", { timeout: 20000 }, async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  for (const m of ["Fix the parser", "Add a test", "Fix the lexer"]) rememberMessage(x.app.storage, x.p.id, m);
  x.host.changes.set(x.p.id, [change]);
  await x.app.refreshStatus();
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Recent messages").click());
  const filter = view.root.querySelector<HTMLInputElement>('input[aria-label="Filter recent messages"]')!;
  assert.ok(document.activeElement === filter, "the filter takes the focus");
  const items = () => [...view.root.querySelectorAll("[role=menuitem]")].map((i) => i.textContent);
  assert.equal(items().length, 3);
  await settled(() => {
    filter.value = "lex";
    filter.dispatchEvent(new Event("input", { bubbles: true }));
  });
  assert.deepEqual(items(), ["Fix the lexer"]);
  await settled(() => filter.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true })));
  assert.equal(x.app.state.commitMessage, "Fix the lexer");
});

test("a failed push says why in plain words, and offers Pull, then push only when the remote is ahead", { timeout: 20000 }, async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  x.host.changes.set(x.p.id, [change]);
  await x.app.refreshStatus();
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  const text = () => view.root.textContent ?? "";

  x.host.pushError = "fatal: could not read Username for 'https://example.com': terminal prompts disabled";
  await settled(() => x.app.git("push"));
  assert.match(text(), /Git could not sign in to the remote\. Sign in with git in a terminal on the machine running Flockdeck/);
  assert.doesNotMatch(text(), /Pull, then push/, "pulling does not help a push that could not sign in");

  x.host.pushError = " ! [rejected]        main -> main (fetch first)";
  await settled(() => x.app.git("push"));
  assert.match(text(), /Push rejected/);
  assert.match(text(), /The remote has commits you do not have\. Pull them, then push\./);
  assert.ok(button(view.root, "Pull, then push"));
});

test("Ctrl+Enter from the changed files goes to the commit message, past each row's Tab stops", { timeout: 20000 }, async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  x.host.changes.set(x.p.id, [change, { ...change, path: "b.txt" }]);
  await x.app.refreshStatus();
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  const row = view.root.querySelector<HTMLButtonElement>(".change-path")!;
  row.focus();
  await settled(() => row.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", ctrlKey: true, bubbles: true, cancelable: true })));
  assert.equal(document.activeElement?.getAttribute("aria-label"), "Commit message");
  assert.equal(x.host.calls.filter((c) => c.method === "vcs.commit").length, 0, "it does not commit from the list");
});

test("a first line longer than tools show is said under the commit box, as it is typed", async (t) => {
  assert.equal(subjectHint("Fix the orchard gate\n\n" + "x".repeat(200)), undefined, "the body is any length");
  assert.equal(subjectHint("x".repeat(subjectFits)), undefined);
  assert.equal(subjectHint("é".repeat(subjectFits + 1)), `The first line is ${subjectFits + 1} characters. Git log and most tools show about ${subjectFits}; the rest can go below a blank line.`);
  const x = await fakeDesk();
  t.after(x.done);
  await x.app.switchProject(x.p.id);
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  const hint = () => view.root.querySelector(".commit [aria-live]")!.textContent;
  assert.equal(hint(), "");
  await settled(() => x.app.store.set({ commitMessage: "y".repeat(80) }));
  assert.match(hint()!, /^The first line is 80 characters\./);
});

test("the commit box says when a session is working in the same checkout, and not one working elsewhere", async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  const here = x.host.addSession(x.p.id, "Fix login");
  const docs = x.host.addSession(x.p.id, "Docs", { checkout: "/o-docs" });
  // Added after the page connected, they reach it as changes.
  x.host.setSession(here.id, { state: "idle" });
  x.host.setSession(docs.id, { state: "working" });
  await x.app.switchProject(x.p.id);
  const view = await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {})));
  t.after(() => view.unmount());
  const said = () => view.root.querySelector(".commit .is-waiting")?.textContent;
  await until(() => x.app.state.sessions?.length === 2);
  await settled();
  assert.equal(said(), undefined, "an idle session in this checkout and one working in another say nothing");
  await settled(() => x.host.setSession(here.id, { state: "working" }));
  await until(() => !!said());
  assert.equal(said(), "Fix login is working in this checkout. A file being written now would be committed half done: check the diff, or commit once it stops.");
  await settled(() => x.host.setSession(here.id, { state: "waiting" }));
  await until(() => !said());
  // Waiting, it wrote a.txt a moment ago, which is checked.
  x.host.changes.set(x.p.id, [{ path: "a.txt", index: " ", worktree: "M", conflict: false }]);
  await settled(() => x.app.refreshStatus());
  await settled(() => x.host.setSession(here.id, { writes: [{ path: "a.txt", at: new Date(Date.now() - 5000).toISOString() }] }));
  await until(() => !!said());
  assert.match(said()!, /^Fix login wrote a\.txt \d+ s ago\. Check the diff to see that it is finished\.$/);
  await settled(() => x.app.store.set({ unchecked: new Set(["a.txt"]) }));
  await until(() => !said());
});

test("the commit box names a session that wrote a checked file in the last few minutes, even once it stops", () => {
  const now = Date.parse("2026-12-15T10:05:00Z");
  const at = (s: number) => new Date(now - s * 1000).toISOString();
  const session = (name: string, more: Partial<Session>): Session =>
    ({ id: name, conversationId: "", projectId: "p", checkout: "", name, state: "idle", stateSince: "", background: 0, startedBy: "user", launchId: "l", ...more }) as Session;
  const place = { projectId: "p", folder: "", root: "/o", checked: ["src/a.ts", "src/b.ts"] };
  // Newest first, as the host sends them.
  const api = session("api", { writes: [{ path: "src/c.ts", at: at(10) }, { path: "src/a.ts", at: at(40) }] });
  assert.equal(writersText([api], place, now), "api wrote src/a.ts 40 s ago. Check the diff to see that it is finished.");
  assert.equal(writersText([api], { ...place, checked: ["src/c.ts", "src/a.ts"] }, now), "api wrote src/c.ts and 1 other checked file 10 s ago. Check the diff to see that it is finished.");
  assert.equal(writersText([api], { ...place, checked: ["src/b.ts"] }, now), undefined, "a file not checked is not named");
  assert.equal(writersText([api], place, now + recentWrite), undefined, "a write five minutes old is not named");
  assert.equal(writersText([{ ...api, checkout: "/o-tree" }], place, now), undefined, "a session in another worktree");
  assert.equal(writersText([{ ...api, projectId: "q" }], place, now), undefined);
  assert.equal(
    writersText([{ ...api, state: "working" }], place, now),
    "api is working in this checkout, and wrote src/a.ts 40 s ago. A file being written now would be committed half done: check the diff, or commit once it stops.",
  );
  // A repository in a project folder that holds several: the session names paths in the folder.
  const multi = session("web", { writes: [{ path: "web/src/a.ts", at: at(90) }] });
  assert.equal(writersText([multi], { ...place, folder: "/o/web", checked: ["src/a.ts"] }, now), "web wrote src/a.ts 2 min ago. Check the diff to see that it is finished.");
  // An older host sends no writes: a working session is still named.
  assert.match(writersText([session("old", { state: "working" })], place, now)!, /^old is working in this checkout\. /);
});

test("a partly staged file is committed as staged by default, whole by choice, and an older host's whole commit is said", async (t) => {
  const open = async (minor?: number) => {
    const host = new FakeHost();
    if (minor !== undefined) host.minor = minor;
    const p = host.addProject("orchard", "/o", { "a.txt": "one\n", "b.txt": "two\n" });
    host.changes.set(p.id, [
      { path: "a.txt", index: "M", worktree: "M", conflict: false },
      { path: "b.txt", index: ".", worktree: "M", conflict: false },
    ]);
    const c = createClient(host.connect, { backoff: [0.01] });
    const app = deskController(c);
    t.after(() => (app.dispose(), c.close()));
    await until(() => typeof app.state.status === "object");
    await app.switchProject(p.id);
    await until(() => typeof app.state.status === "object");
    const view = await mount(h(App.Provider, { value: app }, h(ChangesTool, {})));
    t.after(() => view.unmount());
    await settled(() => app.store.set({ commitMessage: "Fix" }));
    const sent = () => host.calls.filter((x) => x.method === "vcs.commit").map((x) => x.params.staged);
    return { host, app, view, sent };
  };
  const now = await open();
  assert.ok(button(now.view.root, "Commit staged parts"), "the default takes what is staged");
  await settled(() => button(now.view.root, "Commit staged parts").click());
  await until(() => now.sent().length === 1);
  assert.deepEqual(now.sent(), [true]);

  const whole = await open();
  await settled(() => button(whole.view.root, "Commit whole files").click());
  await until(() => whole.sent().length === 1);
  assert.deepEqual(whole.sent(), [undefined]);

  const older = await open(10);
  assert.ok(button(older.view.root, "Commit 2"));
  assert.ok(![...older.view.root.querySelectorAll("button")].some((b) => b.textContent === "Commit whole files"));
  assert.ok(older.view.root.textContent!.includes("a.txt is partly staged, and Commit takes it whole. To commit only the staged parts, update Flockdeck on"));
  await settled(() => button(older.view.root, "Commit 2").click());
  await until(() => older.sent().length === 1);
  assert.deepEqual(older.sent(), [undefined]);
});
