// Comments on a diff's lines, and sending them to the session in the checkout.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { ReviewComment, Session } from "../../proto/ts/proto.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { DiffTab } from "../src/changes/DiffTab.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { commentOrder, placeComments, rangeOf, reviewPrompt, sessionsIn, shownText, type DiffLineAt } from "../src/review/draftComments.ts";
import { commentStepText } from "../src/review/Comments.tsx";
import { Announcer } from "../src/app/announce.tsx";
import { whyNotSay } from "../src/sessions/say.ts";
import { button, mount, settled, until, window, isOff } from "./dom.ts";

const at = (line: number, text: string, side: "new" | "old" = "new", path = "a.ts"): DiffLineAt => ({ path, side, line, text });
const comment = (id: string, line: number, lines: string[], body: string, extra: Partial<ReviewComment> = {}): ReviewComment => ({
  id, path: "a.ts", side: "new", line, endLine: line + lines.length - 1, lines, body, ...extra,
});

test("a range runs between two lines of one side of one file, and only over lines shown", () => {
  const shown = shownText([at(3, "a"), at(4, "b"), at(5, "c"), at(9, "z"), at(4, "gone", "old")]);
  assert.deepEqual(rangeOf(shown, at(5, "c"), at(3, "a")), { path: "a.ts", side: "new", line: 3, endLine: 5, lines: ["a", "b", "c"] });
  // Over a gap between hunks, or onto the other side, it is the line last pointed at.
  assert.deepEqual(rangeOf(shown, at(3, "a"), at(9, "z")), { path: "a.ts", side: "new", line: 9, endLine: 9, lines: ["z"] });
  assert.deepEqual(rangeOf(shown, at(3, "a"), at(4, "gone", "old")), { path: "a.ts", side: "old", line: 4, endLine: 4, lines: ["gone"] });
});

test("a comment shows after its last line while its lines are as they were, and is outdated once they change", () => {
  const lines = [at(3, "a"), at(4, "b changed"), at(5, "c")];
  const kept = comment("1", 3, ["a"], "x");
  const changed = comment("2", 4, ["b"], "y");
  const range = comment("3", 3, ["a", "b changed", "c"], "z");
  const gone = comment("4", 40, ["far"], "w");
  const elsewhere = comment("5", 1, ["q"], "v", { path: "other.ts" });
  const { after, outdated } = placeComments([kept, changed, range, gone, elsewhere], lines);
  assert.deepEqual([...after.entries()].map(([k, cs]) => [k, cs.map((c) => c.id)]), [["new:3:a.ts", ["1"]], ["new:5:a.ts", ["3"]]]);
  // A file the view does not show is not its business.
  assert.deepEqual(outdated.map((c) => c.id), ["2", "4"]);
});

test("a comment whose lines a commit moved but left as they were stays on them, named where they are now", () => {
  // Two lines were added above: "b" and "c" are now 6 and 7, unchanged.
  const lines = [at(1, "new 1"), at(2, "new 2"), at(6, "b"), at(7, "c"), at(9, "b")];
  const moved = comment("1", 4, ["b", "c"], "Explain.");
  const { after, outdated, moved: to } = placeComments([moved], lines);
  assert.deepEqual(outdated, []);
  assert.deepEqual([...after.keys()], ["new:7:a.ts"], "after its last line, where it is now");
  assert.equal(to.get("1"), 6, "the nearest place its lines run");
  assert.match(reviewPrompt([moved], new Set(), to), /\na\.ts:6-7\n> b\n> c\nExplain\.$/);
  // Changed, it is outdated, as before.
  assert.deepEqual(placeComments([comment("2", 4, ["b", "changed"], "x")], lines).outdated.map((c) => c.id), ["2"]);
});

test("in a whole review, a draft on a file no longer changed is outdated, not lost; in a view of some files it is another view's", () => {
  const lines = [at(1, "a")];
  const gone = comment("1", 3, ["x"], "Still needed?", { path: "gone.ts" });
  assert.deepEqual(placeComments([gone], lines, { whole: true }).outdated.map((c) => c.id), ["1"]);
  assert.deepEqual(placeComments([gone], lines).outdated, []);
});

test("Next and Previous comment go in the order the review lists the lines, those outdated last, and say where they are", () => {
  const lines = [at(1, "a"), at(2, "b"), at(1, "z", "new", "b.ts")];
  const first = comment("1", 2, ["b"], "x");
  const second = comment("2", 1, ["z"], "y", { path: "b.ts" });
  const old = comment("3", 9, ["q"], "w");
  const { after, outdated } = placeComments([second, old, first], lines);
  assert.deepEqual(commentOrder(after, outdated, lines).map((c) => c.id), ["1", "2", "3"]);
  assert.equal(commentStepText(1, 3, "b.ts:1", 1), "Comment 2 of 3, on b.ts:1.");
  assert.equal(commentStepText(-1, 3, "", 1), "This is the last comment.");
  assert.equal(commentStepText(-1, 3, "", -1), "This is the first comment.");
});

test("a sent comment says to whom it went and when, with the day when not today", async () => {
  const { sentText } = await import("../src/review/draftComments.ts");
  const { clock, day } = await import("../src/app/time.ts");
  const c = { id: "c", path: "a", side: "new" as const, line: 1, endLine: 1, lines: ["a"], body: "b", sentTo: "Moves", sentAt: "2026-12-11T14:05:00Z" };
  const at = new Date(c.sentAt);
  // The clock is the machine's own, 14:05 or 02:05 PM.
  assert.equal(sentText(c, new Date("2026-12-11T15:00:00Z")), `Sent to Moves at ${clock(at)}`);
  assert.equal(sentText({ ...c, resolved: true }, new Date("2026-12-14T15:00:00Z")), `Sent to Moves at ${day(at)}, ${clock(at)}, resolved`);
});

test("the prompt names each file and line, quotes them, and says which have changed", () => {
  const text = reviewPrompt(
    [
      comment("2", 9, ["x", "y", "z", "w"], "Split this up.", { path: "b.go" }),
      comment("1", 12, ["const x = 1;"], "Name the constant."),
      comment("3", 4, ["old()"], "Why remove this?", { side: "old" }),
    ],
    new Set(["1"]),
  );
  assert.equal(
    text,
    [
      "I reviewed the diff of this worktree and left 3 comments. Please address each one, then say by number which you changed, and for any you did not, why.",
      "1. a.ts:4 (a removed line)\n> old()\nWhy remove this?",
      "2. a.ts:12 (these lines have changed since)\n> const x = 1;\nName the constant.",
      "3. b.go:9-12\n> x\n> y\n> z\n> ...\nSplit this up.",
    ].join("\n\n"),
  );
  assert.match(reviewPrompt([comment("1", 1, ["a"], "b")], new Set()), /^I reviewed the diff of this worktree and left a comment\. Please address it, then say what you changed, or why you did not\.\n\na\.ts:1\n/);
});

test("the sessions of a checkout are those working in its folder", () => {
  const s = (id: string, checkout: string, state: Session["state"] = "idle") => ({ id, projectId: "p", checkout, state }) as Session;
  const all = [s("a", "C:\\work\\o"), s("b", "C:/work/o-wt/fix/"), s("c", "C:\\work\\o-wt\\fix", "exited"), { ...s("d", "C:\\work\\o"), projectId: "q" }];
  assert.deepEqual(sessionsIn(all, { projectId: "p", checkout: "" }, "C:\\work\\o").map((x) => x.id), ["a"]);
  assert.deepEqual(sessionsIn(all, { projectId: "p", checkout: "C:\\work\\o-wt\\fix" }, "C:\\work\\o").map((x) => x.id), ["b"]);
});

test("nothing is typed into a session that is asking something, starting or gone", () => {
  const s = (extra: Partial<Session>) => ({ name: "Moves", termId: "t1", state: "idle", ...extra }) as Session;
  assert.equal(whyNotSay(s({})), undefined);
  assert.equal(whyNotSay(s({ state: "working" })), undefined);
  assert.equal(whyNotSay(s({ state: "waiting", waitingFor: "permission" })), "Moves is waiting for an answer. Answer it first");
  assert.equal(whyNotSay(s({ state: "starting" })), "Moves is still starting");
  assert.equal(whyNotSay(s({ state: "exited", termId: undefined })), "Moves is not running");
});

function type(field: HTMLTextAreaElement, text: string) {
  field.value = text;
  field.dispatchEvent(new Event("input", { bubbles: true }));
}

test("a comment written on a range of a diff is kept by the host and sent to the session as one prompt", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "one\nTWO\nthree\n" });
  host.diffs.set("a.ts", "@@ -1,3 +1,3 @@\n one\n-two\n+TWO\n three\n");
  const s = host.addSession(p.id, "Moves");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(DiffTab, { tab: { kind: "diff", path: "a.ts", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("[aria-label='Comment on line 1']"));

  await settled(() => (view.root.querySelector("[aria-label='Comment on line 1']") as HTMLButtonElement).click());
  await settled(() => (view.root.querySelector("[aria-label='Comment on line 3']") as HTMLButtonElement).dispatchEvent(new window.MouseEvent("click", { bubbles: true, shiftKey: true }) as unknown as Event));
  const field = view.root.querySelector("textarea[aria-label='Comment on a.ts:1-3']") as HTMLTextAreaElement;
  assert.ok(field, "the comment is on lines 1 to 3");
  await settled(() => type(field, "Keep the case of these."));
  await settled(() => button(view.root, "Comment").click());
  await until(() => host.comments.length === 1 && view.root.textContent!.includes("1 draft comment"));
  assert.deepEqual(host.comments[0]!.lines, ["one", "TWO", "three"]);
  assert.ok(view.root.querySelector(".diff-comment-body")?.textContent === "Keep the case of these.");

  const send = button(view.root, "Send to Moves");
  send.focus();
  await settled(() => send.click());
  await until(() => host.comments[0]?.sentTo === "Moves");
  // The button goes with the last draft; the focus stays with the comments.
  await until(() => !send.isConnected && !!document.activeElement?.closest(".comments-bar"));
  // Queued, so the host types it once Claude waits at its prompt, never into a question.
  assert.equal(host.sessions.find((x) => x.id === s.id)!.queued, "I reviewed the diff of this worktree and left a comment. Please address it, then say what you changed, or why you did not.\n\na.ts:1-3\n> one\n> TWO\n> three\nKeep the case of these.");
  assert.equal(host.terminals.get(s.termId!)!.input ?? "", "", "nothing is typed past the host");
  assert.match((app.state.toast as { text: string }).text, /^1 comment: Sent to Moves\. Resolve each/);
  // Sent, it stays on its lines, says to whom, and is resolved rather than edited.
  await until(() => /Sent to Moves at /.test(view.root.querySelector(".diff-comment")?.textContent ?? ""));
  assert.match(view.root.querySelector(".comments-bar")!.textContent!, /1 sent comment, 1 open/);
  assert.doesNotMatch(view.root.querySelector(".comments-bar")!.textContent!, /draft/);
  assert.equal([...view.root.querySelectorAll(".diff-comment button")].some((b) => b.textContent === "Edit"), false);
  await settled(() => button(view.root.querySelector(".diff-comment")!, "Resolve").click());
  await until(() => host.comments[0]!.resolved === true && /, resolved/.test(view.root.querySelector(".diff-comment")!.textContent!));
  assert.match(view.root.querySelector(".comments-bar")!.textContent!, /1 sent comment, 0 open/);
  // The button's new name is not read out as it changes, so the window says it.
  assert.match((app.state.toast as { text: string }).text, /^Resolved the comment on a\.ts:1-3\.$/);
  await settled(() => button(view.root.querySelector(".diff-comment")!, "Reopen").click());
  await until(() => host.comments[0]!.resolved === false);
  await until(() => /^Reopened the comment/.test((app.state.toast as { text: string }).text));
});

test("comments to a session that is working or asking are queued after what it has queued, not typed into it", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "one\n" });
  host.diffs.set("a.ts", "@@ -1 +1 @@\n-zero\n+one\n");
  host.comments.push({ id: "c1", path: "a.ts", side: "new", line: 1, endLine: 1, lines: ["one"], body: "Rename.", checkout: "" });
  host.addSession(p.id, "Moves", { state: "waiting", waitingFor: "permission", tool: "Bash", queued: "Then run the tests" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(DiffTab, { tab: { kind: "diff", path: "a.ts", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Send to Moves"));
  const send = button(view.root, "Send to Moves");
  assert.ok(!isOff(send), "a session asking a question can still be sent comments");
  await settled(() => send.click());
  await until(() => host.comments[0]?.sentTo === "Moves");
  assert.match(host.sessions[0]!.queued!, /^Then run the tests\n\nI reviewed the diff/);
  assert.match((app.state.toast as { text: string }).text, /^1 comment: Queued for Moves, to send once it waits at its prompt\./);
});

test("a comment whose lines changed is listed as outdated, and a watch device sees no way to comment", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", { "a.ts": "one\n" });
  host.diffs.set("a.ts", "@@ -1 +1 @@\n-zero\n+one\n");
  host.comments.push({ id: "c1", path: "a.ts", side: "new", line: 1, endLine: 1, lines: ["was"], body: "Rename.", checkout: "" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(DiffTab, { tab: { kind: "diff", path: "a.ts", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".diff-comment.is-outdated"));
  assert.match(view.root.querySelector(".diff-comment.is-outdated")!.textContent!, /a\.ts:1, outdated: these lines have changed since/);
  // No session works in the checkout.
  assert.ok(isOff(button(view.root, "Send to session")));

  host.role = "watch";
  const watcher = deskController(createClient(host.connect), memoryStorage());
  t.after(() => watcher.dispose());
  await settled();
  const watched = await mount(h(App.Provider, { value: watcher }, h(DiffTab, { tab: { kind: "diff", path: "a.ts", checkout: "" } })));
  t.after(() => watched.unmount());
  await until(() => !!watched.root.querySelector(".diff-row"));
  assert.ok(watched.root.querySelector("[aria-label^='Comment on']") === null);
  assert.ok(watched.root.querySelector(".comments-bar") === null);
});

test("the phone's diff numbers its lines, and a tap on one writes a comment the desk sees", { timeout: 20000 }, async (t) => {
  const { Review } = await import("../src/phone/review/Review.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "new\n" });
  host.changes.set(p.id, [{ path: "a.ts", index: " ", worktree: "M", conflict: false }]);
  host.diffs.set("a.ts", "@@ -1 +1 @@\n-old\n+new\n");
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Review, { onOpen: () => {} })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("[aria-expanded]"));
  await settled(() => (view.root.querySelector("[aria-expanded]") as HTMLButtonElement).click());
  await until(() => !!view.root.querySelector("[aria-label='Comment on removed line 1']"));
  await settled(() => (view.root.querySelector("[aria-label='Comment on removed line 1']") as HTMLButtonElement).click());
  await settled(() => type(view.root.querySelector("textarea[aria-label='Comment on a.ts:1 (a removed line)']") as HTMLTextAreaElement, "Keep it."));
  await settled(() => button(view.root, "Comment").click());
  await until(() => host.comments.length === 1);
  assert.deepEqual({ ...host.comments[0], id: "" }, { id: "", path: "a.ts", side: "old", line: 1, endLine: 1, lines: ["old"], body: "Keep it.", checkout: "" });
});

test("on the phone, Next comment opens the file the next comment is in and says which of how many", { timeout: 20000 }, async (t) => {
  const { Review } = await import("../src/phone/review/Review.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "new\n", "b.ts": "bee\n" });
  host.changes.set(p.id, [
    { path: "a.ts", index: " ", worktree: "M", conflict: false },
    { path: "b.ts", index: " ", worktree: "M", conflict: false },
  ]);
  host.diffs.set("a.ts", "@@ -1 +1 @@\n-old\n+new\n");
  host.diffs.set("b.ts", "@@ -1 +1 @@\n-bea\n+bee\n");
  host.comments.push(
    { id: "c1", path: "a.ts", side: "new", line: 1, endLine: 1, lines: ["new"], body: "One.", checkout: "" },
    { id: "c2", path: "b.ts", side: "new", line: 1, endLine: 1, lines: ["bee"], body: "Two.", checkout: "" },
  );
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => {} }), h(Announcer, {})]));
  t.after(() => view.unmount());
  await until(() => /2 comments/.test(view.root.querySelector(".comments-bar")?.textContent ?? ""));
  assert.ok(view.root.querySelector("[data-comment]") === null, "no file is open");
  await settled(() => button(view.root, "Next comment").click());
  await until(() => (document.activeElement as HTMLElement | null)?.dataset.comment === "c1");
  await settled(() => button(view.root, "Next comment").click());
  await until(() => (document.activeElement as HTMLElement | null)?.dataset.comment === "c2");
  assert.match(view.root.querySelector(".comments-bar")!.textContent!, /Comment 2 of 2/);
  await until(() => /Comment 2 of 2, on b\.ts:1\./.test(view.root.textContent!));
});

test("a comment's buttons say which comment, and the focus stays in the diff when its editor closes or it is deleted", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", { "a.ts": "one\n" });
  host.diffs.set("a.ts", "@@ -1 +1 @@\n-zero\n+one\n");
  host.comments.push({ id: "c1", path: "a.ts", side: "new", line: 1, endLine: 1, lines: ["one"], body: "Rename.", checkout: "" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(DiffTab, { tab: { kind: "diff", path: "a.ts", checkout: "" } })));
  t.after(() => view.unmount());
  const named = (label: string) => view.root.querySelector<HTMLButtonElement>(`[aria-label='${label}']`);
  await until(() => !!named("Edit the comment on a.ts:1"));

  // Edit takes the focus to the editor; Escape gives it back to Edit, drawn again.
  named("Edit the comment on a.ts:1")!.focus();
  await settled(() => named("Edit the comment on a.ts:1")!.click());
  const field = view.root.querySelector<HTMLTextAreaElement>("textarea")!;
  assert.ok(document.activeElement === field);
  await settled(() => field.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true })));
  await settled();
  assert.ok(document.activeElement === named("Edit the comment on a.ts:1"), document.activeElement?.outerHTML);

  // Deleted, the comment takes its buttons with it; the focus goes to the number of its line.
  named("Delete the comment on a.ts:1")!.focus();
  await settled(() => named("Delete the comment on a.ts:1")!.click());
  await until(() => !view.root.querySelector(".diff-comment"));
  await settled();
  assert.ok(document.activeElement === named("Comment on line 1"), document.activeElement?.outerHTML);
});

test("the bar says what the session does with the comments sent, and resolves those on lines changed since in one", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "one\ntwo\n" });
  host.diffs.set("a.ts", "@@ -1,2 +1,2 @@\n-zero\n+one\n two\n");
  const sentAt = new Date(Date.now() - 60_000).toISOString();
  host.comments.push(
    { id: "c1", path: "a.ts", side: "new", line: 1, endLine: 1, lines: ["one"], body: "Rename.", checkout: "", sentTo: "Moves", sentAt },
    // Written on a line the session has changed since.
    { id: "c2", path: "a.ts", side: "new", line: 2, endLine: 2, lines: ["tow"], body: "Typo.", checkout: "", sentTo: "Moves", sentAt },
  );
  const s = host.addSession(p.id, "Moves", { state: "idle", queued: "I reviewed the diff", stateSince: new Date(Date.now() - 120_000).toISOString() });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(DiffTab, { tab: { kind: "diff", path: "a.ts", checkout: "" } })));
  t.after(() => view.unmount());
  const bar = () => view.root.querySelector(".comments-bar")?.textContent ?? "";
  await until(() => /2 sent comments, 2 open: Moves gets them once it is at its prompt/.test(bar()));
  host.setSession(s.id, { state: "working", queued: undefined });
  await until(() => /2 open: Moves is working on them/.test(bar()));
  host.setSession(s.id, { state: "idle" });
  await until(() => /2 open: Moves has finished: read its reply, then resolve each one it dealt with/.test(bar()));
  assert.match(bar(), /1 open comment is on lines changed since it was written/);
  await settled(() => button(view.root.querySelector(".comments-bar")!, "Resolve it").click());
  await until(() => host.comments.find((x) => x.id === "c2")!.resolved === true);
  assert.notEqual(host.comments.find((x) => x.id === "c1")!.resolved, true, "one on lines as they were is left to the person");
  await until(() => /2 sent comments, 1 open/.test(bar()) && !/changed since it was written/.test(bar()));
});
