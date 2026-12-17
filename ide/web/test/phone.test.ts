// Imported first: it gives the components below a DOM.
import { button, clipboard, mount, settled, until, window, isOff } from "./dom.ts";
import { test } from "node:test";
import { h } from "preact";
import { unreachableText } from "../src/devices/model.ts";
import { clock, day } from "../src/app/time.ts";
import { reason, usageLine } from "../src/phone/sessions/groups.ts";
import { cardPositions } from "../src/phone/cards/model.ts";
import { shortChoice } from "../src/phone/term/keys.ts";
import assert from "node:assert/strict";
import type { Session } from "../../proto/ts/proto.ts";
import { roster } from "../src/phone/sessions/groups.ts";
import { Controller } from "../src/app/controller.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { createNav } from "../src/phone/app/nav.ts";
import { PhoneNav } from "../src/phone/app/navContext.ts";
import { counts, diffLines } from "../src/phone/review/diffLines.ts";
import { optionsLine, startBlocked } from "../src/phone/start/rules.ts";
import { effortHint, permissionModes, queueHelps } from "../src/sessions/model.ts";
import { Roster } from "../src/phone/sessions/Roster.tsx";
import { Cards } from "../src/phone/cards/Cards.tsx";
import { Start } from "../src/phone/start/Start.tsx";
import { teamStartHint } from "../src/team/model.ts";
import { toMergeText } from "../src/trees/model.ts";
import { keyData, keys, textSizes, typedChar, withCtrl } from "../src/phone/term/keys.ts";
import { Controls } from "../src/phone/term/Controls.tsx";
import { Latest } from "../src/term/Latest.tsx";
import { FakeTerm } from "../src/phone/term/fake.ts";
import { PhoneTerminal } from "../src/phone/term/PhoneTerminal.tsx";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { Review } from "../src/phone/review/Review.tsx";
import { PhoneShell } from "../src/phone/app/PhoneShell.tsx";
import { Search } from "../src/phone/files/Search.tsx";
import { useState } from "preact/hooks";
import { sayData, TypedNotSent, typePrompt } from "../src/sessions/say.ts";
import { readWebFile, ruleOf } from "./webfiles.ts";

/** A phone's controls under a fake terminal, on a host with one working session. */
async function phoneControls(t: { after(f: () => unknown): void }, role: "owner" | "watch" = "owner", send?: (d: string) => Promise<unknown>, extra: Partial<Session> = {}) {
  const host = new FakeHost();
  host.role = role;
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "working", termId: "t1", ...extra });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.sessions);
  const term = new FakeTerm();
  const sent: string[] = [];
  const nav = createNav();
  const view = await mount(
    h(
      App.Provider,
      { value: app },
      h(
        PhoneNav.Provider,
        { value: nav },
        h(Latest, { term: term.term }),
        h(Controls, { t: term, session: s, asking: false, send: send ?? (async (d: string) => void sent.push(d)), onError: () => {} }),
      ),
    ),
  );
  t.after(() => view.unmount());
  return { app, host, session: s, term, sent, nav, root: view.root };
}

/** Types into a field as a keyboard does: the value changes, then input fires. */
const typeInto = (field: HTMLTextAreaElement | HTMLInputElement, value: string) =>
  settled(() => {
    field.value = value;
    field.dispatchEvent(new InputEvent("input", { bubbles: true }));
  });

const session = (id: string, state: Session["state"], extra: Partial<Session> = {}): Session => ({
  id, conversationId: id, projectId: "p1", checkout: "/x", name: id, state, stateSince: "2026-12-01T10:00:00Z", background: 0,
  startedBy: "user", launchId: "l", filesTouched: [], ...extra,
});

test("the roster puts waiting sessions first, then working, then idle", () => {
  const groups = roster([session("a", "idle"), session("b", "working"), session("c", "waiting"), session("d", "exited", { projectId: "p2" })]);
  assert.deepEqual(groups.map((g) => [g.title, g.sessions.map((s) => s.id)]), [["Needs you", ["c"]], ["Working", ["b"]], ["Idle", ["a", "d"]]]);
  assert.deepEqual(roster([session("a", "idle"), session("d", "idle", { projectId: "p2" })], "p2").flatMap((g) => g.sessions.map((s) => s.id)), ["d"]);
});

test("the session that has waited longest is first, and the newest work is first", () => {
  const at = (t: string) => ({ stateSince: `2026-12-01T${t}:00Z` });
  const groups = roster([
    session("w-late", "waiting", at("10:05")), session("w-early", "waiting", at("09:00")),
    session("b-early", "working", at("09:00")), session("b-late", "working", at("10:05")),
  ]);
  assert.deepEqual(groups.map((g) => g.sessions.map((s) => s.id)), [["w-early", "w-late"], ["b-late", "b-early"]]);
});

test("the key row sends what a keyboard sends", () => {
  assert.deepEqual(keys.map((k) => k.data), ["\x1b", "\t", "\x1b[Z", "\x1b[A", "\x1b[B", "\x1b[D", "\x1b[C", "\r", "\n", "\x7f", "\x03"]);
  assert.equal(keyData("\x1b[A", true), "\x1bOA");
  assert.equal(keyData("\x1b[Z", true), "\x1b[Z");
});

test("Ctrl turns a character into its control key, as a terminal keyboard does", () => {
  for (const [char, code] of [["c", "\x03"], ["C", "\x03"], ["a", "\x01"], ["[", "\x1b"], [" ", "\x00"], ["?", "\x7f"]] as const) assert.equal(withCtrl(char), code, char);
  // No control code, and none from a letter that capitalises to two ("ß" is "SS").
  for (const char of ["1", "é", "ß", "ab"]) assert.equal(withCtrl(char), undefined, char);
  assert.equal(typedChar("ls", "lsx"), "x");
  assert.equal(typedChar("ls", "xls"), "x");
  assert.equal(typedChar("ls", "l"), undefined, "a deletion");
  assert.equal(typedChar("ls", "lsxy"), undefined, "a paste");
  assert.equal(typedChar("ls", "ab"), undefined);
});

test("Ctrl then a letter in the field sends the control key once, and the field keeps its text", { timeout: 20000 }, async (t) => {
  const { root, sent } = await phoneControls(t);
  const ctrl = button(root, "Ctrl");
  const field = root.querySelector<HTMLTextAreaElement>(".phone-say textarea")!;
  await typeInto(field, "ls");
  await settled(() => ctrl.click());
  assert.equal(ctrl.getAttribute("aria-pressed"), "true", "Ctrl shows it is on");
  await typeInto(field, "lsc");
  assert.deepEqual(sent, ["\x03"]);
  assert.equal(field.value, "ls");
  assert.equal(ctrl.getAttribute("aria-pressed"), "false");
  // Off again, so the next letter is typed.
  await typeInto(field, "lsc");
  assert.deepEqual(sent, ["\x03"]);
  assert.equal(field.value, "lsc");
});

test("while Claude works, Queue keeps what is typed for the host to send at its prompt", { timeout: 20000 }, async (t) => {
  const { root, host, session, sent } = await phoneControls(t);
  const field = root.querySelector<HTMLTextAreaElement>(".phone-say textarea")!;
  await typeInto(field, "then run the tests");
  await settled(() => button(root, "Queue").click());
  await until(() => field.value === "");
  assert.deepEqual(host.calls.filter((c) => c.method === "sessions.queue").map((c) => c.params), [{ id: session.id, text: "then run the tests", was: "" }]);
  assert.deepEqual(sent, [], "nothing was typed into the terminal");
});

test("Queue says what it does beside it, as a touch screen shows no tooltip, until something is queued", { timeout: 20000 }, async (t) => {
  const { queueText } = await import("../src/phone/term/Controls.tsx");
  const { root } = await phoneControls(t);
  assert.ok(root.textContent!.includes(queueText));
  assert.equal(queueText, "Queue sends what you typed once Claude waits at its prompt, not while it works.");
  const queued = await phoneControls(t, "owner", undefined, { queued: "then run the tests" });
  assert.ok(!queued.root.textContent!.includes(queueText));
});

test("on a slow link Queue says it is queueing, and Send waits for it", { timeout: 20000 }, async (t) => {
  const { root, host } = await phoneControls(t);
  const field = root.querySelector<HTMLTextAreaElement>(".phone-say textarea")!;
  await typeInto(field, "then run the tests");
  host.holding.add("sessions.queue");
  await settled(() => button(root, "Queue").click());
  assert.ok(isOff(button(root, "Queueing...")), "it says the request is on its way");
  assert.ok(isOff(button(root, "Send")), "and nothing else goes meanwhile");
  await settled(() => host.release());
  await until(() => field.value === "");
});

test("while Claude asks, Queue is offered too, and says it replaces the prompt already queued; at its prompt there is only Send", { timeout: 20000 }, async (t) => {
  const asking = await phoneControls(t, "owner", undefined, { state: "waiting", waitingFor: "permission", tool: "Bash", queued: "then run the tests" });
  const labels = (root: HTMLElement) => [...root.querySelectorAll(".phone-say button")].map((b) => b.textContent);
  assert.deepEqual(labels(asking.root), ["Replace queued", "Send"]);
  const idle = await phoneControls(t, "owner", undefined, { state: "idle" });
  assert.deepEqual(labels(idle.root), ["Send"]);
  assert.ok(queueHelps({ state: "starting" }) && !queueHelps({ state: "finished" }));
});

test("Needs you says how long each session has waited", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Asks", { state: "waiting", waitingFor: "question", stateSince: new Date(Date.now() - 5 * 60_000).toISOString() });
  host.addSession(p.id, "Works", { state: "working", tool: "Bash" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  const view = await mount(h(App.Provider, { value: app }, h(Roster, { onOpen: () => {}, onBranch: () => {}, onStart: () => {}, onTeam: () => {} })));
  t.after(() => view.unmount());
  const line = (name: string) => [...view.root.querySelectorAll(".phone-row-text")].find((r) => r.querySelector("b")?.textContent === name)?.querySelector(".muted")?.textContent;
  await until(() => !!line("Asks"));
  assert.equal(line("Asks"), "asked a question, 5 min ago");
  assert.equal(line("Works"), "Bash", "only those waiting for you say how long");
});

test("Send and Queue say why they are off: nothing typed, or no connection", { timeout: 20000 }, async (t) => {
  const { root, host, app } = await phoneControls(t);
  // No retry outlives the test.
  t.after(() => app.transport.close());
  const why = (label: string) => button(root, label).getAttribute("title");
  assert.equal(why("Send"), "Type what to send");
  assert.equal(why("Queue"), "Type what to queue");
  await typeInto(root.querySelector<HTMLTextAreaElement>(".phone-say textarea")!, "go on");
  host.down = true;
  host.disconnect();
  await until(() => why("Send") === "Not connected");
  assert.equal(why("Queue"), "Not connected");
});

test("what is typed while a prompt is being sent stays in the field once it has gone", { timeout: 20000 }, async (t) => {
  const sent: string[] = [];
  let release = () => {};
  const held = new Promise<void>((r) => (release = r));
  const { root } = await phoneControls(t, "owner", async (d) => {
    sent.push(d);
    await held;
  });
  const field = root.querySelector<HTMLTextAreaElement>(".phone-say textarea")!;
  await typeInto(field, "fix the tests");
  await settled(() => button(root, "Send").click());
  await typeInto(field, "fix the tests and then");
  await settled(release);
  await until(() => sent.length === 2);
  await settled();
  assert.equal(field.value, " and then");
});

test("a key or a prompt sent goes to the newest output, and Latest shows only while scrolled up", { timeout: 20000 }, async (t) => {
  const { root, term, sent } = await phoneControls(t);
  const latest = () => [...root.querySelectorAll("button")].find((b) => b.textContent === "Latest");
  const bottom = () => term.term.buffer.active.viewportY;
  term.term.buffer.active.baseY = 100;
  await settled(() => term.scrollTo(40));
  await settled(() => latest()!.click());
  assert.equal(bottom(), 100);
  assert.equal(latest(), undefined);

  await settled(() => term.scrollTo(40));
  await settled(() => button(root, "Esc").click());
  assert.equal(bottom(), 100, "after a key");
  assert.equal(latest(), undefined);

  await settled(() => term.scrollTo(40));
  const field = root.querySelector<HTMLTextAreaElement>(".phone-say textarea")!;
  await typeInto(field, "hi");
  await settled(() => button(root, "Send").click());
  assert.deepEqual(sent, ["\x1b", "\x1b[200~hi\x1b[201~", "\r"]);
  assert.equal(bottom(), 100, "after a prompt");
});

test("find in the phone's terminal goes back from the newest output, both ways, and says when nothing matches, with the whole conversation to search", { timeout: 20000 }, async (t) => {
  const { root, term, nav, session } = await phoneControls(t);
  term.lines = ["$ ls", "orchard one", "orchard two"];
  await settled(() => button(root, "Find").click());
  const field = root.querySelector<HTMLInputElement>('input[aria-label="Find in terminal"]')!;
  const said = () => root.querySelector(".phone-find [aria-live]")!.textContent;
  assert.equal(said(), "");
  await typeInto(field, "orchard");
  assert.equal(said(), "2 of 2");
  await settled(() => button(root, "Previous").click());
  assert.equal(said(), "1 of 2");
  await settled(() => button(root, "Next").click());
  assert.equal(said(), "2 of 2");
  assert.deepEqual(term.finds, [["orchard", true], ["orchard", true], ["orchard", false]]);
  await typeInto(field, "quince");
  // It says how far back it looked: the lines the terminal keeps.
  assert.equal(said(), "No matches in the last 10,000 lines");
  // What the terminal no longer keeps, the session's conversation has: it opens on the first message that says it.
  await settled(() => button(root, "Search the whole conversation").click());
  assert.deepEqual(nav.get().screen, { kind: "conversation", projectId: session.projectId, conversationId: session.conversationId, title: "Moves", find: "quince" });
  assert.equal(nav.get().tab, "start");
  // Find again closes it.
  await settled(() => button(root, "Find").click());
  assert.ok(root.querySelector(".phone-find") === null);
});

test("with Select on, a drag selects on the phone, and Copy copies the selection or says the browser refused", { timeout: 20000 }, async (t) => {
  const { root, term } = await phoneControls(t);
  const copy = () => button(root, "Copy");
  const status = () => root.querySelector(".phone-term-tools [role=status]")?.textContent;
  await settled(() => button(root, "Select").click());
  assert.equal(term.touchSelects, true);
  assert.equal(isOff(copy()), true, "nothing is selected yet");
  await settled(() => term.select("npm test"));
  const written = clipboard(t, async () => "");
  await settled(() => copy().click());
  assert.deepEqual(written, ["npm test"]);
  assert.equal(status(), "Copied.");

  // The test's clipboard, which goes after the test, now refuses.
  navigator.clipboard.writeText = () => Promise.reject(new Error("denied"));
  await settled(() => term.select("make"));
  assert.equal(status(), "", "a new selection clears the last copy's note");
  await settled(() => copy().click());
  assert.equal(status(), "The browser did not allow copying.");

  // Off again, a drag scrolls, here and on the desktop.
  await settled(() => button(root, "Select").click());
  assert.equal(term.touchSelects, false);
});

test("the phone renames, pins and ends a session as the desktop does, and a watching phone is offered none of them", { timeout: 20000 }, async (t) => {
  const screen = async (role: "owner" | "watch", state: Session["state"] = "idle") => {
    const host = new FakeHost();
    host.role = role;
    const p = host.addProject("orchard", "/work/orchard");
    // No process, so no terminal to draw.
    const s = host.addSession(p.id, "Moves", { state, termId: undefined });
    const app = new Controller(createClient(host.connect), memoryStorage());
    t.after(() => app.dispose());
    await until(() => app.state.conn.status === "connected" && !!app.state.sessions);
    const view = await mount(h(App.Provider, { value: app }, h(PhoneTerminal, { session: s })));
    t.after(() => view.unmount());
    const labels = () => [...view.root.querySelectorAll("button")].map((b) => b.textContent);
    return { host, app, root: view.root, labels };
  };
  const { host, app, root } = await screen("owner");
  await settled(() => button(root, "Rename...").click());
  const named = app.state.dialog;
  assert.equal(named?.kind, "rename");
  await (named?.kind === "rename" && named.run("Planting"));
  assert.equal(host.sessions[0]!.name, "Planting");
  await settled(() => button(root, "Pin to top").click());
  await until(() => !!host.sessions[0]!.pinned);
  await settled(() => button(root, "End session...").click());
  const ending = app.state.dialog;
  assert.ok(ending?.kind === "confirm" && /^End "/.test(ending.title), "End asks first");
  assert.equal(host.sessions.length, 1);
  await ending.run();
  assert.equal(host.sessions.length, 0);

  // An exited session has no process to end: it only leaves the list, which asks first.
  const exited = await screen("owner", "exited");
  assert.ok(!exited.labels().includes("End session...") && exited.labels().includes("Remove from list..."), exited.labels().join(", "));
  await settled(() => button(exited.root, "Remove from list...").click());
  const removing = exited.app.state.dialog;
  assert.ok(removing?.kind === "confirm" && removing.title.endsWith('from the list?') && removing.action === "Remove", JSON.stringify(removing));
  await removing.run();
  assert.equal(exited.host.sessions.length, 0);
  const watching = (await screen("watch")).labels();
  assert.ok(!watching.includes("Rename...") && !watching.includes("Pin to top") && !watching.includes("End session..."), `a watching phone offers ${watching.join(", ")}`);
});

test("said text is followed by Enter, and cannot end its own paste", () => {
  assert.deepEqual(sayData("hi", false), ["hi", "\r"]);
  assert.deepEqual(sayData("a\x1b[201~\nb", true), ["\x1b[200~a[201~\rb\x1b[201~", "\r"]);

  // A marker hidden inside another one is taken apart too.
  assert.deepEqual(sayData("a\x1b[20\x1b[201~1~b", true), ["\x1b[200~a[20[201~1~b\x1b[201~", "\r"]);
});

test("a prompt whose Enter is lost says it was typed, so it is not typed twice; one that never arrived does not", async () => {
  const typed: string[] = [];
  const failing = (at: number) => async (data: string) => {
    if (typed.length === at) throw new Error("The connection was lost");
    typed.push(data);
  };
  await typePrompt(failing(-1), "one\ntwo", true);
  assert.deepEqual(typed, ["\x1b[200~one\rtwo\x1b[201~", "\r"], "the lines of a pasted prompt stay");
  typed.length = 0;
  await assert.rejects(typePrompt(failing(1), "hi", false), (e: Error) => e instanceof TypedNotSent && /Press Enter there to send it\.$/.test(e.message));
  typed.length = 0;
  await assert.rejects(typePrompt(failing(0), "hi", false), (e: Error) => !(e instanceof TypedNotSent) && e.message === "The connection was lost");
});

test("said text carries no control keys", () => {
  // Escape sequences, Ctrl+C and the like would reach the prompt as keys
  // rather than text. Tabs and line breaks stay.
  assert.deepEqual(sayData("a\x1b[Z\x03b\tc\x7f\x9bd", true), ["\x1b[200~a[Zb\tcd\x1b[201~", "\r"]);
  assert.deepEqual(sayData("a\x1b[Zb", false), ["a[Zb", "\r"]);
});

test("Start is held while a photo uploads", () => {
  const ready = { readOnly: false, projectId: "p1", uploading: false, branchError: undefined };
  assert.equal(startBlocked(ready), undefined);
  assert.match(startBlocked({ ...ready, uploading: true })!, /upload/);
  assert.ok(startBlocked({ ...ready, projectId: undefined }));
});

test("a diff is signed line by line and counted", () => {
  const lines = diffLines("diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1,2 @@\n-a\n+b\n+c\n");
  assert.deepEqual(lines.map((l) => l.sign + l.text), ["@@@ -1 +1,2 @@", "−a", "+b", "+c"]);
  assert.equal(counts(lines), "+2 −1");
});

test("the phone commits what is checked and keeps a rejected push", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "a" });
  host.changes.set(p.id, [{ path: "a.ts", index: " ", worktree: "M", conflict: false }]);
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  const until = async (ok: () => boolean) => {
    for (let i = 0; i < 200 && !ok(); i++) await new Promise((r) => setTimeout(r, 5));
    assert.ok(ok());
  };
  await until(() => typeof app.state.status === "object");
  app.store.set({ commitMessage: "fix" });
  await app.commit(host.changes.get(p.id)!);
  assert.equal(app.state.commitMessage, "");
  assert.deepEqual(host.calls.find((c) => c.method === "vcs.commit")!.params.paths, ["a.ts"]);
  host.pushError = "fetch first";
  assert.equal(await app.git("push"), false);
  assert.match(app.state.pushRejected!, /fetch first/);
  app.dispose();
  app.transport.close();
});

test("the phone can undo the last commit as the desk does, with its changes and message kept", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "a" });
  host.changes.set(p.id, [{ path: "a.ts", index: " ", worktree: "M", conflict: false }]);
  host.headMessage = "Fix the parser";
  host.headParents = ["b".repeat(40)];
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => undefined }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => !!button(view.root, "Undo last commit..."));
  await settled(() => button(view.root, "Undo last commit...").click());
  const dialog = () => view.root.querySelector<HTMLElement>('[role="dialog"]')!;
  await until(() => !!view.root.querySelector('[role="dialog"]'));
  assert.match(dialog().textContent!, /Undo "Fix the parser"\?/);
  await settled(() => button(dialog(), "Undo commit").click());
  await until(() => host.calls.some((c) => c.method === "vcs.reset"));
  assert.deepEqual(host.calls.filter((c) => c.method === "vcs.reset").map((c) => c.params.mode), ["soft"]);
  await until(() => app.state.commitMessage === "Fix the parser");
});

test("the phone stages and unstages a file's hunks, and then commits the staged parts", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "a" });
  host.changes.set(p.id, [{ path: "a.ts", index: "M", worktree: "M", conflict: false }]);
  host.diffs.set("a.ts", "@@ -1 +1 @@\n-one\n+ONE\n@@ -9 +9 @@\n-nine\n+NINE\n");
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, h(Review, { onOpen: () => undefined, show: "a.ts" })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".phone-diff"));
  await settled(() => button(view.root, "Stage hunks").click());
  const side = (name: string) => view.root.querySelector<HTMLElement>(`section[aria-label="${name}"]`);
  await until(() => !!side("Not staged") && !!side("Staged"));
  assert.match(side("Not staged")!.textContent!, /^Not staged: 2 hunks/);
  const buttons = (name: string, label: string) => [...side(name)!.querySelectorAll("button")].filter((b) => b.textContent === label);
  await settled(() => buttons("Not staged", "Stage")[1]!.click());
  await until(() => host.calls.some((c) => c.method === "vcs.hunk"));
  await settled(() => buttons("Staged", "Unstage")[0]!.click());
  await until(() => host.calls.filter((c) => c.method === "vcs.hunk").length === 2);
  assert.deepEqual(
    host.calls.filter((c) => c.method === "vcs.hunk").map((c) => [c.params.action, c.params.hunk, c.params.version]),
    [["stage", 1, "v1"], ["unstage", 0, "v1"]],
  );
  // Partly staged, the file is committed as staged.
  await settled(() => app.store.set({ commitMessage: "Fix" }));
  await settled(() => button(view.root, "Commit staged parts").click());
  await until(() => host.calls.some((c) => c.method === "vcs.commit"));
  assert.equal(host.calls.find((c) => c.method === "vcs.commit")!.params.staged, true);
});

test("the phone's Review reads each diff once, and names the folder of files that share a name", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "src/index.ts": "a", "web/index.ts": "b", "index.ts": "c", "main.go": "d" });
  host.changes.set(
    p.id,
    ["src/index.ts", "web/index.ts", "index.ts", "main.go"].map((path) => ({ path, index: " ", worktree: "M", conflict: false })),
  );
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, h(Review, { onOpen: () => undefined })));
  t.after(() => view.unmount());
  await until(() => host.calls.filter((c) => c.method === "vcs.diff").length === 4);
  await new Promise((r) => setTimeout(r, 300));
  assert.equal(host.calls.filter((c) => c.method === "vcs.diff").length, 4, "each diff read once");
  const rows = [...view.root.querySelectorAll(".phone-change-name b")].map((b) => b.textContent);
  assert.deepEqual(rows, ["index.ts src", "index.ts web", "index.ts top folder", "main.go"]);
});

test("the phone's Review reads again only the diffs of files whose status changed or that were written to", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const paths = ["a.ts", "b.ts", "c.ts"];
  const p = host.addProject("orchard", "/o", Object.fromEntries(paths.map((x) => [x, x])));
  host.changes.set(p.id, paths.map((path) => ({ path, index: " ", worktree: "M", conflict: false })));
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, h(Review, { onOpen: () => undefined })));
  t.after(() => view.unmount());
  const reads = () => host.calls.filter((c) => c.method === "vcs.diff").map((c) => c.params.path as string);
  await until(() => reads().length === 3);
  // b.ts is staged, so its row changes; c.ts is written to and keeps its row.
  host.changes.set(p.id, [
    { path: "a.ts", index: " ", worktree: "M", conflict: false },
    { path: "b.ts", index: "M", worktree: " ", conflict: false },
    { path: "c.ts", index: " ", worktree: "M", conflict: false },
  ]);
  host.emit("files.changed", { projectId: p.id, paths: ["c.ts"] });
  await until(() => reads().length === 5);
  await new Promise((r) => setTimeout(r, 300));
  assert.deepEqual(reads().slice(3).sort(), ["b.ts", "c.ts"], "a.ts is not read again");
});

test("the phone's Push opens the push plan, and after an amend offers only force with lease", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "a" });
  host.changes.set(p.id, [{ path: "a.ts", index: " ", worktree: "M", conflict: false }]);
  const old = "c".repeat(40);
  const info = (id: string, subject: string) => ({ id, parents: [], author: "Ada", email: "ada@example.com", date: "2026-03-01T10:00:00Z", subject });
  host.pushPlan = { branch: "main", remote: "origin", target: "main", commits: [info("d".repeat(40), "Fix, amended")], replaced: [info(old, "Fix")], lease: old };
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => undefined }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Push...").click());
  await until(() => !!view.root.querySelector('[role="dialog"]')?.textContent?.includes("As of the last fetch"));
  const d = view.root.querySelector<HTMLElement>('[role="dialog"]')!;
  assert.ok(d.textContent!.includes("This replaces commits on origin/main"));
  assert.ok(![...d.querySelectorAll("button")].some((b) => b.textContent === "Push"), "a plain push is not offered");
  await settled(() => button(d, "Force push with lease").click());
  await until(() => host.calls.some((c) => c.method === "vcs.push"));
  assert.equal(host.calls.find((c) => c.method === "vcs.push")!.params.lease, old);
});

test("the phone's Review shows how Pull goes here, with Ask again, and opens Branches, where the tags are", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "a" });
  p.pullMode = "rebase";
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => undefined }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  assert.ok(view.root.textContent!.includes("Pull rebases here."));
  await settled(() => button(view.root, "Ask again").click());
  await until(() => !view.root.textContent!.includes("Pull rebases here."));
  assert.deepEqual(host.calls.filter((c) => c.method === "projects.setPullMode").map((c) => c.params.mode), [undefined]);
  await settled(() => button(view.root, "Branches...").click());
  await until(() => !!view.root.querySelector('[role="dialog"]'));
  assert.match(ruleOf("src/phone/review/review.css", ".phone .branch-list .change-path"), /min-height: var\(--target-phone\)/);
});

test("the phone's Review compares the branch with another on its own screen, with Back to Review", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.ts": "a" });
  host.branches = ["main", "old"];
  host.compared = { onlyA: [], onlyB: [{ id: "b".repeat(40), parents: [], author: "Ann", email: "ann@example.com", date: "2026-12-01T10:00:00Z", subject: "Old work" }] };
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => undefined }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Compare branches...").click());
  await until(() => view.root.querySelectorAll("select").length === 2);
  const pick = view.root.querySelectorAll<HTMLSelectElement>("select")[1]!;
  pick.value = "old";
  await settled(() => pick.dispatchEvent(new Event("input", { bubbles: true })));
  await until(() => view.root.textContent!.includes("In old, not in main (1)"));
  assert.deepEqual(host.calls.filter((c) => c.method === "vcs.compareBranches").map((c) => [c.params.a, c.params.b]), [["main", "old"]]);
  await settled(() => button(view.root, "Back to Review").click());
  assert.ok(button(view.root, "Compare branches..."));
});

test("a row's second line says what the spec says (p-list)", () => {
  const s = (over: object) => ({ id: "a", state: "waiting", background: 0, stateSince: "", ...over }) as unknown as Parameters<typeof reason>[0];
  const asked = [{ id: "r", sessionId: "a", outcome: "open", toolName: "Edit", toolInput: { file_path: "/home/me/x/submit.ts" } }] as unknown as Parameters<typeof reason>[2];
  assert.equal(reason(s({ waitingFor: "permission", tool: "Edit" }), "orchard", asked), "wants to edit submit.ts");
  assert.equal(reason(s({ waitingFor: "plan" }), "orchard"), "plan ready");
  assert.equal(reason(s({ waitingFor: "spawn", tool: "mcp__flockdeck__spawn" }), "orchard"), "wants to start a helper");
  assert.equal(reason(s({ waitingFor: "startup" }), "orchard"), "asks something before it starts");
  assert.equal(reason(s({ state: "working", tool: "Bash", background: 2 }), "orchard"), "Bash, 2 in background");
  assert.equal(reason(s({ state: "idle" }), "orchard"), "orchard");
  assert.equal(usageLine({ statusLine: true, windows: [{ name: "seven_day", percent: 61 }], sessions: [{ id: "a", costUsd: 3.05 }] }), "Weekly limit 61%. Session cost ~$3.05.");
  assert.equal(usageLine(undefined), "");
});

test("Claude's long choices are shortened for the buttons (p-keys)", () => {
  assert.equal(shortChoice("2. Yes, allow all edits during this session (shift+tab)"), "2. Yes, all edits this session");
  assert.equal(shortChoice("3. No, and tell Claude what to do differently (esc)"), "3. No (esc)");
  assert.equal(shortChoice("1. Yes"), "1. Yes");
});

test("the card counter counts only the cards still open", () => {
  const r = (id: string, outcome: string) => ({ id, outcome }) as never;
  // Seen in the real Claude test: one confirmed, one open, and the open one said "2 of 2".
  assert.deepEqual([...cardPositions([r("a", "confirmed"), r("b", "open")])], []);
  assert.deepEqual([...cardPositions([r("a", "confirmed"), r("b", "open"), r("c", "open")])], [["b", "1 of 2 waiting"], ["c", "2 of 2"]]);
  assert.deepEqual([...cardPositions([r("a", "sent"), r("b", "confirmed")])], []);
});

test("a phone the machine turns away says it is trying, one on another version to reload, one at a relay limit that it is trying again, not that the machine is off", () => {
  const seen = new Date(2026, 11, 8, 19, 51);
  // A relay that has just restarted turns devices away too, so nothing is said of revoking while it tries.
  assert.deepEqual(unreachableText("jim-pc", seen, "refused"), ["Cannot reach jim-pc", "jim-pc isn't available right now. Still trying."]);
  // Turned away for a while, it says what may be the cause and what to do; still not as fact.
  assert.deepEqual(unreachableText("jim-pc", seen, "refused_long"), [
    "Cannot reach jim-pc",
    "jim-pc isn't available right now. If jim-pc was signed out of Flockdeck Remote or remote access was turned off, turn it on there. If this device was removed from jim-pc, forget jim-pc here and pair again. Still trying.",
  ]);
  // The relay not answering is this device's connection or the relay, not the machine.
  assert.deepEqual(unreachableText("jim-pc", seen, "relay"), ["Cannot reach Flockdeck Remote", "Check that this device is online. It connects by itself once it is. Still trying."]);
  // Back after a week, the day is said with the time.
  assert.match(unreachableText("jim-pc", seen, "unreachable", new Date(2026, 11, 15, 9))[1], new RegExp(`^Last seen ${day(seen)}, ${clock(seen)}\\.`));
  assert.match(unreachableText("jim-pc", seen, "unreachable", new Date(2026, 11, 8, 21))[1], new RegExp(`^Last seen ${clock(seen)}\\.`));
  const [versionTitle, versionLine] = unreachableText("jim-pc", seen, "version");
  assert.equal(versionTitle, "Update this page to continue");
  assert.match(versionLine, /Reload the page\. If that does not help, update Flockdeck on jim-pc\.$/);
  const [offTitle, offText] = unreachableText("jim-pc", seen, "unreachable");
  assert.equal(offTitle, "Cannot reach jim-pc");
  // Asleep is the likeliest, and the page keeps trying, as each of the others says.
  assert.match(offText, /^Last seen .*\. Check that it is on, awake and online\. Still trying\.$/);
  // A relay limit is not the machine being off.
  assert.deepEqual(unreachableText("jim-pc", seen, "limit"), ["Cannot reach jim-pc", "Too many connections right now. Trying again."]);
  // Nor is an account whose trial or subscription has ended.
  assert.deepEqual(unreachableText("jim-pc", seen, "lapsed"), [
    "Cannot reach jim-pc",
    "Flockdeck Remote's trial or subscription has ended for this account. Subscribe in Flockdeck on your desktop, under Settings > Remote and account. This page connects by itself once you have.",
  ]);
});

test("the phone keeps clear of the notch and status bar when added to the home screen", () => {
  // The page asks to be drawn under them...
  assert.match(readWebFile("index.html"), /viewport-fit=cover/);
  assert.match(readWebFile("public/manifest.webmanifest"), /"display": "standalone"/);
  // ...so the companion pads itself by the insets.
  const phone = readWebFile("src/phone/app/phone.css").match(/\.phone \{[^}]*\}/)![0];
  for (const side of ["top", "left", "right"]) assert.match(phone, new RegExp(`safe-area-inset-${side}`));
});

test("on the phone every row, tab, key and button is 44 px to the finger", () => {
  // At least 44 px tall: the phone's target, or a length of 44 px or more.
  const tall = (path: string, selector: string) => {
    const m = ruleOf(path, selector).match(/min-height: (var\(--target-phone\)|var\(--phone-tab-height\)|(\d+)px)/);
    assert.ok(m && (m[2] === undefined || Number(m[2]) >= 44), selector);
  };
  tall("src/phone/app/phone.css", ".phone .menu-item");
  tall("src/phone/app/phone.css", ".phone .btn");
  tall("src/phone/app/phone.css", ".phone-tabs button");
  tall("src/phone/files/files.css", ".phone-histories .change-path");
  tall("src/phone/files/files.css", ".phone-result");
  tall("src/phone/sessions/sessions.css", ".phone-row");
  tall("src/phone/sessions/sessions.css", ".phone-row-side");
  tall("src/phone/sessions/sessions.css", ".phone-filter button");
  tall("src/phone/term/term.css", ".phone-keys button");
  tall("src/phone/app/phone.css", ".phone .check");
  tall("src/phone/app/phone.css", ".phone .switch");
  // In the shell's styles, which every view has: a view's own come only with it.
  for (const view of ["src/phone/start/start.css", "src/phone/more/more.css", "src/phone/review/review.css"]) assert.equal(ruleOf(view, ".phone .check"), "", view);
  tall("src/phone/review/review.css", ".phone-change > button");
  tall("src/phone/review/review.css", "button.phone-change");
  assert.match(readWebFile("src/phone/app/phone.css"), /--phone-tab-height: (4[4-9]|[5-9]\d)px/);
});

test("a session's cards sit at the bottom of the screen, where a thumb reaches Allow on a tall phone", () => {
  const rule = ruleOf("src/phone/cards/cards.css", ".phone-body > .cards");
  assert.match(rule, /flex: 1 0 auto/, "it fills the screen's height when it is short");
  assert.match(rule, /justify-content: flex-end/, "and its cards go to the bottom of it");
  assert.match(ruleOf("src/phone/app/phone.css", ".phone-body"), /flex-direction: column/, "the screen it grows in is a column");
});

test("on a touch screen the full IDE's targets are 44 px, and the bars that hold them grow to fit", () => {
  // The rules for a finger, in each file: what the pointer: coarse block holds.
  const coarse = (path: string) => {
    const css = readWebFile(path).replace(/\/\*[\s\S]*?\*\//g, "");
    const at = css.indexOf("@media (pointer: coarse)");
    assert.ok(at >= 0, `${path} has no rules for a finger`);
    return css.slice(at);
  };
  const tokens = coarse("src/styles/tokens.css");
  assert.match(tokens, /--target: var\(--target-phone\)/);
  for (const v of ["--h-tabs", "--h-status"]) assert.match(tokens, new RegExp(`${v}: var\\(--target-phone\\)`), v);
  // Bars of a fixed height that hold buttons or tabs.
  const shell = coarse("src/styles/shell.css");
  for (const sel of [".tool-head", ".dock-head", ".dock-head .tabs", ".command-row", ".chip", ".search-field"]) assert.ok(shell.includes(sel), sel);
  assert.match(shell, /\.stripe \{\s*width: var\(--target\);\s*height: var\(--target\);/);
  assert.match(coarse("src/settings/settings.css"), /\.settings-nav button \{\s*min-height: var\(--target\);/);
  assert.match(coarse("src/team/team.css"), /\.team-line \{\s*min-height: var\(--target\);/);
});

test("the start options say what is set, and offer the modes but not bypassPermissions", () => {
  // Read after "Options": "Options your settings", not "Options defaults".
  assert.equal(optionsLine({ model: "", mode: "", effort: "" }), "your settings");
  assert.equal(optionsLine({ model: "opus", role: "reviewer", mode: "plan", effort: "max" }), "opus, reviewer, plan, max effort");
  assert.deepEqual(permissionModes.map((m) => m.value), ["", "default", "acceptEdits", "plan", "auto", "dontAsk"]);
});

test("the phone's worktrees say how far behind they are, rebase with the desk's two confirms, and remove a merged one with its branch", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "a" });
  host.worktrees.push({ path: "/o-wt/moves", branch: "moves", behind: 25, ahead: 2 }, { path: "/o-wt/done", branch: "done", merged: true });
  host.branches.push("done");
  host.addSession(p.id, "Moves", { state: "working", checkout: "/o-wt/moves" });
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => undefined }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  const row = (name: string) => [...view.root.querySelectorAll<HTMLElement>(".phone-tree")].find((r) => r.querySelector("b")!.textContent!.includes(name))!;
  await until(() => !!row("moves") && !!row("done") && host.calls.some((c) => c.method === "vcs.branches"));
  await settled();
  assert.match(row("moves").textContent!, /25 commits behind main, stale/);
  assert.match(ruleOf("src/phone/review/review.css", ".phone-tree .phone-actions button"), /min-height: var\(--target-phone\)/);

  const dialog = () => view.root.querySelector<HTMLElement>('[role="dialog"]')!;
  await settled(() => button(row("moves"), "Rebase onto main").click());
  await settled(() => button(dialog(), "Continue...").click());
  await until(() => /while Moves is running/.test(dialog()?.textContent ?? ""));
  await settled(() => button(dialog(), "Rebase anyway").click());
  await until(() => host.calls.some((c) => c.method === "vcs.integrate" && c.params.checkout === "/o-wt/moves"));

  await settled(() => button(row("done"), "Remove...").click());
  await until(() => /and branch done, which is merged/.test(dialog()?.textContent ?? ""));
  await settled(() => button(dialog(), "Remove with branch").click());
  await until(() => host.calls.some((c) => c.method === "vcs.worktrees.remove"));
  assert.equal(host.calls.find((c) => c.method === "vcs.worktrees.remove")!.params.deleteBranch, true);
});

test("the phone says how each worktree merges, makes a worktree, and prunes a stale one", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.ts": "a" });
  host.worktrees.push({ path: "/o-wt/moves", branch: "moves", ahead: 1 }, { path: "/o-wt/go\u202ene", branch: "gone", prunable: true });
  host.order.push({ path: "/o-wt/moves", clean: false });
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => undefined }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".phone-tree"));
  assert.match(view.root.querySelector(".phone-tree")!.textContent!, /conflicts with main: rebase it first/);
  assert.match(ruleOf("src/phone/review/review.css", ".phone-new-tree > *"), /min-height: var\(--target-phone\)/);

  const field = view.root.querySelector<HTMLInputElement>("input[aria-label='New branch name']")!;
  await settled(() => {
    field.value = "docs";
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await settled(() => button(view.root, "Create worktree").click());
  await until(() => host.calls.some((c) => c.method === "vcs.worktrees.create" && c.params.branch === "docs"));

  await settled(() => button(view.root, "Prune 1 stale...").click());
  const dialog = () => view.root.querySelector<HTMLElement>('[role="dialog"]')!;
  // A folder's name can hold any character: the dialog spells them out.
  await until(() => (dialog()?.textContent ?? "").includes("/o-wt/go\\u{202e}ne"));
  await settled(() => button(dialog(), "Prune").click());
  await until(() => host.calls.some((c) => c.method === "vcs.worktrees.prune"));
});

test("the phone shows a worktree's branch diff, and undoes a hunk of it as the desk does", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.ts": "a" });
  host.worktrees.push({ path: "/o-wt/moves", branch: "moves", ahead: 1 });
  host.merge = { ...host.merge, diff: "diff --git a/n.txt b/n.txt\n@@ -14,3 +14,3 @@\n 14\n-15\n+fifteen\n 16\n" };
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => undefined }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Show the diff"));
  await settled(() => button(view.root, "Show the diff").click());
  await until(() => !!view.root.querySelector(".branch-hunk-bar button"));
  await settled(() => view.root.querySelector<HTMLButtonElement>(".branch-hunk-bar button")!.click());
  const dialog = () => view.root.querySelector<HTMLElement>('[role="dialog"]')!;
  await settled(() => button(dialog(), "Undo change").click());
  await until(() => host.calls.some((c) => c.method === "vcs.undoHunk"));
  assert.equal(host.calls.find((c) => c.method === "vcs.undoHunk")!.params.checkout, "/o-wt/moves");
});

test("the phone's branch diff has no link to the desk's checks tab", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.ts": "a" });
  host.worktrees.push({ path: "/o-wt/moves", branch: "moves", ahead: 1 });
  host.merge = { ...host.merge, diff: "diff --git a/n.txt b/n.txt\n@@ -14,3 +14,3 @@\n 14\n-15\n+fifteen\n 16\n" };
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => undefined }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Show the diff"));
  await settled(() => button(view.root, "Show the diff").click());
  await until(() => !!view.root.querySelector(".branch-hunk-bar button"));
  // The checks are on the phone's Review already; the link opened desk tabs the phone does not show.
  assert.equal([...view.root.querySelectorAll("button")].some((b) => b.textContent === "Show checks"), false);
});

test("each Viewed box and Undo button of a branch diff says which file and lines it is for", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.ts": "a" });
  host.worktrees.push({ path: "/o-wt/moves", branch: "moves", ahead: 1 });
  host.merge = {
    ...host.merge,
    diff: "diff --git a/n.txt b/n.txt\n@@ -14,3 +14,3 @@\n 14\n-15\n+fifteen\n 16\ndiff --git a/m.txt b/m.txt\n@@ -1 +1 @@\n-a\n+b\n",
  };
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => undefined }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Show the diff"));
  await settled(() => button(view.root, "Show the diff").click());
  await until(() => view.root.querySelectorAll(".branch-hunk-bar button").length === 2);
  const boxes = [...view.root.querySelectorAll<HTMLInputElement>(".diff-file-head input[type=checkbox]")].map((b) => b.getAttribute("aria-label"));
  assert.deepEqual(boxes, ["n.txt viewed", "m.txt viewed"]);
  const undos = [...view.root.querySelectorAll(".branch-hunk-bar button")].map((b) => b.getAttribute("aria-label"));
  assert.deepEqual(undos, ["Undo this change to n.txt, lines 14 to 16...", "Undo this change to m.txt, line 1..."]);
});

test("at 320px a branch diff wraps long names and lines, and its Viewed and Undo are a finger's size", () => {
  assert.match(ruleOf("src/review/review.css", ".diff-file-head > .grow"), /overflow-wrap: anywhere/);
  assert.match(ruleOf("src/review/review.css", ".branch-line .diff-text"), /overflow-wrap: anywhere/);
  assert.match(ruleOf("src/phone/review/review.css", ".phone .branch-hunk-bar button"), /min-height: var\(--target-phone\)/);
  assert.match(ruleOf("src/phone/review/review.css", ".phone .diff-file-head .check"), /min-height: var\(--target-phone\)/);
});

test("the merge card counts each check's outcome beside why the merge is blocked", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.ts": "a" });
  host.worktrees.push({ path: "/o-wt/side", branch: "side", ahead: 1 });
  const run = (name: string, exit: number) => ({ projectId: "p", commit: host.merge.commit, name, command: "x", exit, startedAt: "", logFile: name });
  host.checks = { present: true, allowed: true, commit: host.merge.commit, dirty: false, checks: [{ name: "test", command: "x" }, { name: "lint", command: "y" }], runs: [run("test", 0), run("lint", 1)] };
  host.merge = { ...host.merge, blocked: "lint failed." };
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => undefined }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => /Checks: 1 passed, 1 failed/.test(view.root.textContent!));
  assert.match(view.root.textContent!, /Blocked: lint failed\./);
});

test("from an older host, the phone's search reads the project's file names again after changes on disk only when a search needs them", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.minor = 6;
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "x\n" });
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => !!app.state.projects);
  app.store.set({ projectId: p.id });
  let type: (q: string) => void = () => {};
  function Field() {
    const [query, setQuery] = useState("");
    type = setQuery;
    return h(Search, { query, onQuery: setQuery, onOpen: () => {} });
  }
  const view = await mount(h(App.Provider, { value: app }, h(Field, null)));
  t.after(() => view.unmount());
  const reads = () => host.calls.filter((c) => c.method === "files.names").length;
  await until(() => reads() === 1);
  for (let i = 0; i < 20; i++) host.touch(p.id, `new${i}.ts`, "x\n");
  await new Promise((r) => setTimeout(r, 300));
  await settled();
  assert.equal(reads(), 1, "with no search, changes on disk read no names");
  await settled(() => type("new1"));
  await until(() => view.root.textContent!.includes("new19.ts"));
  assert.equal(reads(), 2, "a search reads them once");
});

test("the phone's search asks the host for the names that match", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "src/Controller.ts": "x\n", "b.ts": "x\n" });
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => !!app.state.projects);
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(Search, { query: "ctrl", onQuery: () => {}, onOpen: () => {} })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Controller.ts"));
  const asked = host.calls.map((c) => c.method);
  assert.ok(asked.includes("files.find") && !asked.includes("files.names"), asked.join(", "));
});

test("the phone's status line says this machine when the page is on the machine, and encrypted when it is remote", async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const { Frame } = await import("../src/phone/app/PhoneShell.tsx");
  const { createNav } = await import("../src/phone/app/nav.ts");
  const { RemoteContext } = await import("../src/devices/Remote.tsx");
  const status = async (remote: boolean) => {
    const frame = h(Frame, { nav: createNav(), title: "desk", children: null });
    const remoteInfo = { machineId: "m", leave: () => {}, forget: () => {}, trouble: undefined };
    const view = await mount(remote ? h(RemoteContext.Provider, { value: remoteInfo }, frame) : frame);
    t.after(() => view.unmount());
    return view.root.querySelector(".phone-status")!.textContent;
  };
  assert.equal(await status(false), "this machine");
  assert.equal(await status(true), "encrypted");
});

test("the status line names how the page reaches its machine: from the machine itself, over the network, or through the relay", async () => {
  const { linkWord } = await import("../src/phone/app/PhoneShell.tsx");
  for (const host of ["localhost", "127.0.0.1", "[::1]"]) assert.equal(linkWord(false, false, host), "this machine", host);
  assert.equal(linkWord(false, false, "192.168.1.20"), "this network");
  assert.equal(linkWord(false, false, "jim-pc.local"), "this network");
  assert.equal(linkWord(false, true, "remote.example"), "encrypted");
  assert.equal(linkWord(true, true, "remote.example"), "offline");
});

// iOS draws the keyboard over the page: the phone fits what it leaves, and
// the tab bar and the terminal's tools make room while a field is typed in.
test("on a touch screen a text field puts the phone in typing, which hides the tab bar and the terminal's tools", async (t) => {
  const { Frame } = await import("../src/phone/app/PhoneShell.tsx");
  const { createNav } = await import("../src/phone/app/nav.ts");
  const { onScreenKeyboard } = await import("../src/phone/app/keyboard.ts");
  const field = (tag: "textarea" | "input", type?: string) => {
    const el = window.document.createElement(tag);
    if (type) el.setAttribute("type", type);
    return el as unknown as Element;
  };
  assert.equal(onScreenKeyboard(field("textarea"), true), true);
  assert.equal(onScreenKeyboard(field("input", "search"), true), true);
  assert.equal(onScreenKeyboard(field("input", "checkbox"), true), false);
  assert.equal(onScreenKeyboard(field("textarea"), false), false, "a desktop keyboard takes no room");

  const matchMedia = window.matchMedia;
  window.matchMedia = ((q: string) => ({ matches: q === "(pointer: coarse)", addEventListener() {}, removeEventListener() {} })) as unknown as typeof window.matchMedia;
  t.after(() => (window.matchMedia = matchMedia));
  const view = await mount(h(Frame, { nav: createNav(), title: "desk", children: h("textarea", { "aria-label": "Type to Claude" }) }));
  t.after(() => view.unmount());
  const phone = view.root.querySelector(".phone")!;
  const say = view.root.querySelector("textarea")!;
  assert.equal(phone.classList.contains("is-typing"), false);
  await settled(() => say.focus());
  assert.equal(phone.classList.contains("is-typing"), true);
  await settled(() => say.blur());
  assert.equal(phone.classList.contains("is-typing"), false);

  for (const sel of [".phone.is-typing .phone-tabs", ".phone.is-typing .phone-term-tools"]) assert.match(ruleOf("src/phone/app/phone.css", sel), /display: none/, sel);
  assert.match(ruleOf("src/phone/app/phone.css", ".phone"), /height: var\(--phone-height, 100dvh\)/);
});

test("on the phone the notice is as wide as the screen and sits above the tab bar", () => {
  const area = ruleOf("src/phone/app/phone.css", ".phone .toast-area");
  assert.match(area, /top: auto/);
  assert.match(area, /bottom: calc\(var\(--phone-tab-height\)/);
  assert.match(ruleOf("src/phone/app/phone.css", ".phone .toast"), /width: auto/);
  assert.match(ruleOf("src/phone/app/phone.css", ".phone .toast .icon-btn"), /min-height: var\(--target-phone\)/);
});

test("Open the desktop layout on a phone has a way back: Phone layout in the status bar", { timeout: 20000 }, async (t) => {
  const { Adaptive } = await import("../src/phone/app/Adaptive.tsx");
  const { StatusBar } = await import("../src/app/StatusBar.tsx");
  const { More } = await import("../src/phone/more/More.tsx");
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.ts": "a" });
  // The desktop window's status bar stands in for the desktop window, which brings the desk.
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const more = await mount(h(App.Provider, { value: app }, h(More, { onWhatsNew: () => {} })));
  t.after(() => more.unmount());
  await settled(() => [...more.root.querySelectorAll("button")].find((b) => b.textContent!.includes("Open the desktop layout"))!.click());
  assert.equal(app.state.fullIde, true);
  const view = await mount(h(App.Provider, { value: app }, h(Adaptive, { desk: () => h(StatusBar, {}) })));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Phone layout").click());
  assert.equal(app.state.fullIde, false);
  // On a desktop-sized window the desk has no such button.
  app.store.set({ width: "wide", fullIde: true });
  await settled();
  assert.equal([...view.root.querySelectorAll("button")].some((b) => b.textContent === "Phone layout"), false);
});

test("More says which settings are the desktop layout's, and its All settings row opens them there", { timeout: 20000 }, async (t) => {
  const { More } = await import("../src/phone/more/More.tsx");
  const host = new FakeHost();
  host.addProject("orchard", "/o");
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const more = await mount(h(App.Provider, { value: app }, h(More, { onWhatsNew: () => {} })));
  t.after(() => more.unmount());
  const row = [...more.root.querySelectorAll("button")].find((b) => b.textContent!.startsWith("All settings"))!;
  assert.equal(row.textContent, "All settingsappearance, editor, terminal, keys, the project's other settings, Claude and the account, in the desktop layout›");
  await settled(() => row.click());
  assert.equal(app.state.fullIde, true);
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "settings")), "Settings is open there");
});

test("More's Help and logs row says what is there and opens Settings on Help and logs in the desktop layout", { timeout: 20000 }, async (t) => {
  const { More, helpText } = await import("../src/phone/more/More.tsx");
  const host = new FakeHost();
  host.addProject("orchard", "/o");
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const more = await mount(h(App.Provider, { value: app }, h(More, { onWhatsNew: () => {} })));
  t.after(() => more.unmount());
  const row = [...more.root.querySelectorAll("button")].find((b) => b.textContent!.startsWith("Help and logs"))!;
  assert.ok(row, "More has the row");
  assert.ok(row.textContent!.includes(helpText));
  await settled(() => row.click());
  assert.equal(app.state.fullIde, true);
  assert.equal(app.state.settingsPage, "help");
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "settings")), "Settings is open there");
});

test("More has screen reader mode, the phone's own, so a screen reader user need not open the desktop layout", { timeout: 20000 }, async (t) => {
  const { More } = await import("../src/phone/more/More.tsx");
  const { screenReaderHint } = await import("../src/settings/Row.tsx");
  const host = new FakeHost();
  host.role = "watch";
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const more = await mount(h(App.Provider, { value: app }, h(More, { onWhatsNew: () => {} })));
  t.after(() => more.unmount());
  const reader = () => [...more.root.querySelectorAll<HTMLInputElement>('input[role="switch"]')].find((i) => i.parentElement!.textContent === "Screen reader mode");
  await until(() => !!reader());
  assert.equal(document.getElementById(reader()!.getAttribute("aria-describedby")!)!.textContent, `${screenReaderHint} Off by default.`);
  assert.equal(reader()!.disabled, false, "a Watch phone turns on its own");
  await settled(() => reader()!.click());
  assert.equal(app.state.screenReader, true);
  assert.equal(reader()!.checked, true);
});

test("on a Watch device More says what only an Owner device can do there", { timeout: 20000 }, async (t) => {
  const { More } = await import("../src/phone/more/More.tsx");
  const host = new FakeHost();
  host.role = "watch";
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const more = await mount(h(App.Provider, { value: app }, h(More, { onWhatsNew: () => {} })));
  t.after(() => more.unmount());
  await settled();
  assert.ok(more.root.textContent!.includes("Only an Owner device can do this: pair devices, change providers, update Flockdeck."));
  assert.ok(![...more.root.querySelectorAll("button")].some((b) => b.textContent === "Pair a device"));
});

test("a tap on a session row just after the rows moved is held, and a key press is not", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const a = host.addSession(p.id, "Fixes", { state: "working", termId: "t1" });
  host.addSession(p.id, "Docs", { state: "working", termId: "t2" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const { PhoneShell } = await import("../src/phone/app/PhoneShell.tsx");
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  const row = () => view.root.querySelector<HTMLButtonElement>(`[data-focus-key="${a.id}"]`)!;
  const title = () => view.root.querySelector("h1")?.textContent;
  await until(() => !!view.root.querySelector(`[data-focus-key="${a.id}"]`));
  // Fixes stops to ask, and moves to Needs you.
  await settled(() => host.setSession(a.id, { state: "waiting", waitingFor: "permission" }));
  await until(() => view.root.querySelector("section h2")?.textContent === "Needs you");
  await settled(() => row().dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, detail: 1 })));
  assert.notEqual(title(), "Fixes", "the tap is held");
  await settled(() => row().dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, detail: 0 })));
  await until(() => title() === "Fixes");
});

test("a first connection that takes a while says what to check, and offers Try again", { timeout: 20000 }, async (t) => {
  const { Connecting, slowMs } = await import("../src/phone/app/Offline.tsx");
  assert.equal(slowMs, 10_000);
  const host = new FakeHost();
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(Connecting, { slow: 50 })));
  t.after(() => view.unmount());
  assert.ok(!view.root.textContent!.includes("longer than usual"));
  await until(() => view.root.textContent!.includes("longer than usual"));
  assert.match(view.root.textContent!, /This is taking longer than usual\. Check that Flockdeck is running on .+ and that it is online\./);
  assert.ok(button(view.root, "Try again"));
});

test("a question card takes an answer of one's own, sent as typed, beside its choices", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Asks", { state: "waiting", waitingFor: "question", tool: "AskUserQuestion" });
  const questions = [{ question: "Which colour?", multiSelect: false, options: [{ label: "Red", description: "" }, { label: "Blue", description: "" }] }];
  host.requests.push({ id: "q1", sessionId: s.id, kind: "question", toolName: "AskUserQuestion", toolInput: { questions }, openedAt: "2026-12-05T10:00:00Z", outcome: "open" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.requests.length === 1 && app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(Cards, { session: s, onTerminal: () => {}, onBack: () => {} })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".req-own"));
  assert.equal(button(view.root, "Send answer").getAttribute("title"), "Type an answer");
  assert.doesNotMatch(view.root.textContent!, /use the terminal/, "nothing sends it to the terminal for this");
  await typeInto(view.root.querySelector<HTMLTextAreaElement>(".req-own textarea")!, "  Teal, please ");
  await settled(() => button(view.root, "Send answer").click());
  await until(() => host.calls.some((c) => c.method === "requests.answer"));
  assert.deepEqual(host.calls.find((c) => c.method === "requests.answer")!.params, { id: "q1", decision: "choice", choice: "Teal, please", typed: true });
});

test("a card with several questions, one of them multi-select, is answered from the phone at once", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Asks", { state: "waiting", waitingFor: "question", tool: "AskUserQuestion" });
  const questions = [
    { question: "Which colour?", multiSelect: false, options: [{ label: "Red", description: "" }, { label: "Blue", description: "Cooler" }] },
    { question: "Which sizes?", multiSelect: true, options: [{ label: "S", description: "" }, { label: "M", description: "" }, { label: "L", description: "" }] },
  ];
  host.requests.push({ id: "q1", sessionId: s.id, kind: "question", toolName: "AskUserQuestion", toolInput: { questions }, openedAt: "2026-12-05T10:00:00Z", outcome: "open" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.requests.length === 1 && app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(Cards, { session: s, onTerminal: () => {}, onBack: () => {} })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".req-questions"));
  assert.doesNotMatch(view.root.textContent!, /use the terminal/);
  assert.equal(button(view.root, "Send answers").getAttribute("title"), "Answer every question");
  const choose = (label: string) => settled(() => [...view.root.querySelectorAll<HTMLLabelElement>(".req-questions label")].find((l) => l.textContent === label)!.click());
  await choose("Blue");
  assert.equal(button(view.root, "Send answers").getAttribute("title"), "Answer the 1 left");
  await choose("L");
  await choose("S");
  await settled(() => button(view.root, "Send answers").click());
  await until(() => host.calls.some((c) => c.method === "requests.answer"));
  // A multi-select's labels in the order offered, joined as Claude Code joins them.
  assert.deepEqual(host.calls.find((c) => c.method === "requests.answer")!.params, { id: "q1", decision: "choice", answers: { "Which colour?": "Blue", "Which sizes?": "S, L" } });
});

test("a host from before several answers says to update it, on the card's Send", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.minor = 5;
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Asks", { state: "waiting", waitingFor: "question", tool: "AskUserQuestion" });
  const questions = [{ question: "Which sizes?", multiSelect: true, options: [{ label: "S", description: "" }] }];
  host.requests.push({ id: "q1", sessionId: s.id, kind: "question", toolName: "AskUserQuestion", toolInput: { questions }, openedAt: "2026-12-05T10:00:00Z", outcome: "open" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.requests.length === 1 && app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(Cards, { session: s, onTerminal: () => {}, onBack: () => {} })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".req-questions"));
  assert.match(button(view.root, "Send answers").getAttribute("title")!, /^Update Flockdeck on .+ to answer several questions from here\.$/);
  assert.match(view.root.textContent!, /use the terminal/);
});

test("Start session is kept at the bottom of the form, in reach with the keyboard up", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => !!app.state.projectId);
  const view = await mount(h(App.Provider, { value: app }, h(Start, { onStarted: () => {} })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".phone-start-go"));
  assert.ok(button(view.root, "Start session").closest(".phone-start-go"));
  assert.ok(view.root.querySelector("textarea")!.compareDocumentPosition(view.root.querySelector(".phone-start-go")!) & 4, "after the message");
  assert.match(ruleOf("src/phone/start/start.css", ".phone-start-go"), /position: sticky;\s*bottom: 0;/);
});

test("Review says at the top how many branches wait to be merged, and the line goes to their merge cards", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.ts": "a" });
  host.worktrees.push(
    { path: "/o-wt/moves", branch: "moves", ahead: 2 },
    { path: "/o-wt/fix", branch: "fix", ahead: 1 },
    { path: "/o-wt/done", branch: "done", merged: true },
    { path: "/o-wt/gone", branch: "gone", prunable: true },
  );
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, h(Review, { onOpen: () => undefined })));
  t.after(() => view.unmount());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "2 branches to merge"));
  const line = button(view.root, "2 branches to merge");
  const heading = view.root.querySelector<HTMLElement>("#phone-merges")!;
  assert.ok(line.compareDocumentPosition(heading) & 4, "the line is above the merge cards");
  await settled(() => line.click());
  assert.ok(document.activeElement === heading, "and takes the focus to them");
  assert.equal(toMergeText(1), "1 branch to merge");
});

test("with the list narrowed to a project that has no sessions, New session starts in that project", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const a = host.addProject("orchard", "/work/orchard");
  const b = host.addProject("lemons", "/work/lemons");
  host.addSession(a.id, "Busy");
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.sessions && app.state.projects?.length === 2);
  await settled(() => app.switchProject(a.id));
  let started = 0;
  const view = await mount(h(App.Provider, { value: app }, h(Roster, { onOpen: () => {}, onBranch: () => {}, onStart: () => started++, onTeam: () => {} })));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "lemons").click());
  assert.match(view.root.textContent!, /No sessions in lemons/);
  await settled(() => button(view.root, "New session").click());
  assert.equal(started, 1);
  assert.equal(app.state.projectId, b.id);
});

test("the phone's Start offers Role with No role, as the desk does, even before the project has roles", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projects?.length);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(Start, { onStarted: () => {} })));
  t.after(() => view.unmount());
  const role = () => [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Role");
  await until(() => !!role());
  const select = view.root.querySelector<HTMLSelectElement>(`[id="${role()!.getAttribute("for")}"]`)!;
  assert.deepEqual([...select.options].map((o) => o.textContent), ["No role"]);
  assert.match(view.root.textContent!, /Roles are made in Team on the desk/);
  assert.ok(view.root.textContent!.includes(effortHint), "Effort says what it is");
  assert.ok(view.root.textContent!.includes("Your setting (recommended)") && !!button(view.root, "More modes"), "one mode, the rest a step away");
});

test("on the phone a role that can start helpers says it starts a team, and the manager works in the project folder", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.roles = [{ id: "lead", name: "manager", maySpawn: true, briefing: "Splits the work." }, { id: "worker", name: "worker", maySpawn: false, briefing: "One task." }];
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projects?.length);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(Start, { onStarted: () => {} })));
  t.after(() => view.unmount());
  const labelled = (text: string) => {
    const l = [...view.root.querySelectorAll("label")].find((x) => x.textContent === text);
    return l && view.root.querySelector<HTMLInputElement & HTMLSelectElement>(`[id="${l.getAttribute("for")}"]`);
  };
  await until(() => (labelled("Role")?.options.length ?? 0) === 3);
  const pick = (id: string) =>
    settled(() => {
      const select = labelled("Role")!;
      select.value = id;
      select.dispatchEvent(new Event("input", { bubbles: true }));
    });
  await pick("worker");
  assert.ok(!view.root.textContent!.includes(teamStartHint));
  await pick("lead");
  assert.ok(view.root.textContent!.includes(teamStartHint));
  const worktree = [...view.root.querySelectorAll<HTMLInputElement>("input[role=switch], input[type=checkbox]")].find((i) => i.closest("label, .switch-field")?.textContent?.includes("New worktree"));
  assert.ok(worktree, "the project is a git repository, so New worktree is offered");
  assert.equal(worktree.checked, false, "the manager starts in the project folder");
});

test("before any helper the roster has Team, whose Start a team opens Start with the manager role chosen", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Fixes", { state: "idle", termId: "t1" });
  host.roles = [{ id: "worker", name: "worker", maySpawn: false, briefing: "One task." }, { id: "lead", name: "manager", maySpawn: true, briefing: "Splits the work." }];
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projects?.length);
  await settled(() => app.switchProject(p.id));
  const { PhoneShell } = await import("../src/phone/app/PhoneShell.tsx");
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  const row = () => [...view.root.querySelectorAll<HTMLButtonElement>(".phone-row")].find((b) => b.querySelector("b")?.textContent === "Team");
  await until(() => !!row());
  assert.match(row()!.textContent!, /Start a team: a manager session splits the work among helpers/);
  await settled(() => row()!.click());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Start a team" && !b.getAttribute("aria-disabled")));
  await settled(() => [...view.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === "Start a team")!.click());
  await until(() => view.root.textContent!.includes(teamStartHint));
  const l = [...view.root.querySelectorAll("label")].find((x) => x.textContent === "Role")!;
  assert.equal(view.root.querySelector<HTMLSelectElement>(`[id="${l.getAttribute("for")}"]`)!.value, "lead");
});

test("on the phone a session that comes to need you is read out from a region on the page before it", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Docs", { state: "idle", termId: "t1" });
  const fixes = host.addSession(p.id, "Fixes", { state: "working", termId: "t2" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && app.state.sessions?.length === 2);
  const { PhoneShell } = await import("../src/phone/app/PhoneShell.tsx");
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  const regions = () => [...view.root.querySelectorAll("[aria-live=polite]")];
  await until(() => regions().length > 0);
  const before = regions();
  assert.ok(before.every((r) => r.textContent === ""), "nothing said yet");
  host.setSession(fixes.id, { state: "waiting", waitingFor: "permission", tool: "Bash" });
  await until(() => !!app.state.toast);
  await until(() => regions().some((r) => /^Flockdeck\. Fixes /.test(r.textContent!)));
  const spoke = regions().filter((r) => /Fixes/.test(r.textContent!));
  assert.equal(spoke.length, 1, "read once");
  assert.ok(before.includes(spoke[0]!), "from a region that was there before the notice");
});

// An agent writing a file every few seconds made a phone on its session list
// read git's status each time, though only Review shows it.
test("the phone reads git's status again after a change only while Review is open", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "one\n" });
  host.addSession(p.id, "Fixes", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".phone-row"));
  const reads = () => host.calls.filter((c) => c.method === "vcs.status").length;
  const write = async (n: number) => {
    const before = reads();
    host.touch(p.id, "a.txt", `${n}\n`);
    await new Promise((r) => setTimeout(r, 400));
    return reads() - before;
  };
  assert.equal(await write(1), 0, "on the session list");
  await settled(() => button(view.root, "Review").click());
  await until(() => reads() > 0);
  assert.equal(await write(2), 1, "in Review");
  await settled(() => button(view.root, "Sessions").click());
  assert.equal(await write(3), 0, "back on the list");
});

test("the phone's text search says where it looks, lists each file once with its match count, and a match opens its file at its line", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "run\nx\nrun again\n", "b.ts": "and run\n" });
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => !!app.state.projects);
  app.store.set({ projectId: p.id });
  const opened: [string, number | undefined][] = [];
  const view = await mount(h(App.Provider, { value: app }, h(Search, { query: "run", onQuery: () => {}, onOpen: (path, line) => opened.push([path, line]) })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".phone-hits").length === 2);
  assert.equal(view.root.querySelector(".phone-search-scope")?.textContent, "In orchard. Files git ignores, binary files and links are not searched.");
  const files = [...view.root.querySelectorAll(".phone-hits")].map((s) => [s.querySelector("h3")!.textContent, [...s.querySelectorAll(".phone-result")].map((b) => b.getAttribute("aria-label"))]);
  assert.deepEqual(files, [
    ["a.ts 2 matches", ["Line 1: run", "Line 3: run again"]],
    ["b.ts 1 match", ["Line 1: and run"]],
  ]);
  await settled(() => view.root.querySelectorAll<HTMLButtonElement>(".phone-hits .phone-result")[1]!.click());
  assert.deepEqual(opened, [["a.ts", 3]]);
});

test("the phone's text search says when the host stopped at its most results, as the desk does", { timeout: 20000 }, async (t) => {
  const { capText } = await import("../src/search/search.ts");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "run\n".repeat(600) });
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => !!app.state.projects);
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(Search, { query: "run", onQuery: () => {}, onOpen: () => {} })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".phone-hits .phone-result").length === 500);
  assert.equal(capText, "More than 500 results. Narrow the search.");
  assert.ok(view.root.textContent!.includes(capText));
});

test("a find in a terminal past the search's limit says there are more, not an index of 0", async () => {
  const { matchText } = await import("../src/term/held.ts");
  assert.equal(matchText("a", [-1, 1000], 10000), "More than 1,000 matches. Narrow the search.");
  assert.equal(matchText("a", [4, 9], 10000), "5 of 9");
  assert.equal(matchText("a", [-1, 0], 5000), "No matches in the last 5,000 lines");
  assert.equal(matchText("", [0, 3], 10000), "");
});

test("Send tapped twice before it says it is sending types the prompt once", { timeout: 20000 }, async (t) => {
  const typed: string[] = [];
  // Each key takes a while to reach the host, as on a slow link.
  const { root } = await phoneControls(t, "owner", (d) => new Promise((r) => setTimeout(() => r(typed.push(d)), 50)));
  const field = root.querySelector<HTMLTextAreaElement>(".phone-say textarea")!;
  await typeInto(field, "hi");
  const send = button(root, "Send");
  send.click();
  send.click();
  await until(() => typed.includes("\r"));
  await settled();
  assert.deepEqual(typed, ["\x1b[200~hi\x1b[201~", "\r"]);
});

test("a card answered has its outcome read out from a line that was there before, and not the card or its Sending...", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Builder", { state: "waiting", waitingFor: "permission", tool: "Bash" });
  host.requests.push({ id: "r1", sessionId: s.id, kind: "permission", toolName: "Bash", toolInput: { command: "make" }, openedAt: "2026-12-05T10:00:00Z", outcome: "open" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.requests.length === 1 && app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(Cards, { session: s, onTerminal: () => {}, onBack: () => {} })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".req-actions button"));
  const allow = button(view.root, "Allow");
  assert.ok(allow.closest("[aria-live], [role=status], [role=alert]") === null, "the buttons are in no live region");
  const status = view.root.querySelector(".req-live [role=status]");
  assert.ok(status, "the line that says the outcome is there before it");
  assert.equal(status.textContent, "");
  await settled(() => allow.click());
  await until(() => status.textContent !== "");
  assert.ok(status.isConnected, "the same line says it");
  assert.match(status.textContent!, /^Allow.*\. Waiting for Claude to confirm\.$/);
});

test("Text size on the phone says the size it changed to", { timeout: 20000 }, async (t) => {
  const { root, term } = await phoneControls(t);
  const status = () => root.querySelector(".phone-term-tools [role=status]")?.textContent;
  assert.equal(status(), "");
  await settled(() => button(root, "Text size").click());
  assert.equal(status(), `Text size ${textSizes[1]} px.`);
  assert.equal(term.fontSize, textSizes[1]);
});

test("Escape in the phone's Find closes it and gives the focus back to Find", { timeout: 20000 }, async (t) => {
  const { root } = await phoneControls(t);
  await settled(() => button(root, "Find").click());
  const field = root.querySelector<HTMLInputElement>('input[aria-label="Find in terminal"]')!;
  await settled(() => field.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
  assert.ok(root.querySelector(".phone-find") === null);
  assert.ok((window.document.activeElement as unknown as Element) === button(root, "Find"));
});

test("on the phone each merge card says which branch merges into which, and its buttons name the branch", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.ts": "a" });
  host.worktrees.push({ path: "/o-wt/moves", branch: "moves", ahead: 1 }, { path: "/o-wt/fonts", branch: "fonts", ahead: 1 });
  host.merges["/o-wt/moves"] = { ...host.merge, branch: "moves" };
  host.merges["/o-wt/fonts"] = { ...host.merge, branch: "fonts" };
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => undefined }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Merge moves into main") && view.root.textContent!.includes("Merge fonts into main"));
  const labels = [...view.root.querySelectorAll("button")].map((b) => b.getAttribute("aria-label")).filter(Boolean);
  for (const want of ["Merge moves into main...", "Merge fonts into main...", "Show the diff of moves", "Show the diff of fonts"]) assert.ok(labels.includes(want), `${want} in ${labels.join(", ")}`);
});

test("the phone's update row says an update failed and that nothing changed, in place of offering it as if new", { timeout: 20000 }, async (t) => {
  const { UpdateRow } = await import("../src/phone/more/UpdateRow.tsx");
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.ts": "a" });
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const call = app.transport.call.bind(app.transport);
  app.transport.call = ((m: never, p: never) =>
    m === "host.updateStatus"
      ? Promise.resolve({ current: "ide-v0.10.2", versions: ["ide-v0.11.0"], latest: "ide-v0.11.0", available: true, phase: "idle", error: "the download was cut off", working: 0, open: 0, local: false })
      : call(m, p)) as typeof app.transport.call;
  const view = await mount(h(App.Provider, { value: app }, h(UpdateRow, null)));
  t.after(() => view.unmount());
  await until(() => /Update and restart/.test(view.root.textContent!));
  assert.match(view.root.textContent!, /Not updated: The download was cut off\. Nothing was changed\. Try again\./);
});

test("a long session name in the list takes two lines before it is cut, so names that start alike are told apart", () => {
  const rule = ruleOf("src/phone/sessions/sessions.css", ".phone-row-pair .phone-row-text > b");
  assert.match(rule, /white-space: normal/);
  assert.match(rule, /-webkit-line-clamp: 2/);
  assert.match(rule, /-webkit-box-orient: vertical/);
});

test("on a 360 px phone with large text, a long provider name leaves the session's title room", () => {
  const badge = ruleOf("src/phone/app/phone.css", ".phone-head .provider-badge");
  assert.match(badge, /flex: none/, "the title is cut short first");
  const share = Number(badge.match(/max-width: (\d+)%/)?.[1]);
  assert.ok(share > 0 && share <= 50, `the badge takes at most half the header, not ${share}%`);
  assert.match(badge, /overflow: hidden/);
  assert.match(badge, /text-overflow: ellipsis/);
  assert.match(ruleOf("src/styles/shell.css", ".tag-label"), /white-space: nowrap/, "cut on one line");
});

test("typing on a phone on its side, the terminal gets the header's room", () => {
  const css = readWebFile("src/phone/app/phone.css").replace(/\/\*[\s\S]*?\*\//g, "");
  const side = css.slice(css.indexOf("@media (orientation: landscape) and (max-height: 500px)"));
  assert.ok(side.length < css.length, "the phone has rules for its side");
  assert.match(side, /\.phone\.is-typing \.phone-head,\s*\.phone\.is-typing \.phone-status \{\s*display: none;/);
  assert.doesNotMatch(css.slice(0, css.length - side.length), /\.phone\.is-typing \.phone-head/, "upright, the header stays");
});

test("typing as the connection drops, its band keeps only its title and Try again", () => {
  for (const sel of [".phone.is-typing .phone-lost.is-over p", ".phone.is-typing .phone-lost.is-over .btn:not(.btn-primary)"])
    assert.match(ruleOf("src/phone/app/phone.css", sel), /display: none/, sel);
});
