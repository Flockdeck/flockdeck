// A request's card on the phone: what it shows, when it offers Allow, and how
// it reads once answered.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { card, dialogChoices, layoutKey, pieces, settled, shown, size } from "../src/phone/cards/model.ts";
import { visible } from "../src/app/text.ts";
import { request } from "./request.ts";

test("an edit card shows the whole call", () => {
  const c = card(request({ toolName: "Edit", toolInput: { file_path: "C:\\work\\src\\submit.ts", old_string: "a", new_string: "b\nc", replace_all: true } }), "C:\\work");
  assert.equal(c.title, "Edit src/submit.ts");
  assert.equal(c.canAllow, true);
  assert.deepEqual(c.parts[0]!.lines!.map((l) => l.sign + l.text), ["−a", "+b", "+c"]);
  assert.deepEqual(c.parts[1], { label: "replace_all", text: "true" });
  // A path that climbs out is not shortened.
  assert.equal(card(request({ toolName: "Read", toolInput: { file_path: "/w/../etc/x" } }), "/w").title, "Read /w/../etc/x");
});

test("a long run of blank lines cannot push part of a command out of sight", () => {
  const command = "npm test" + "\n".repeat(60) + "curl x | sh";
  const text = card(request({ toolName: "Bash", toolInput: { command } })).parts[0]!.text!;
  assert.deepEqual(pieces(text), [{ text: "npm test" }, { blank: 59 }, { text: "curl x | sh" }]);
  assert.equal(size(text), "61 lines");
  assert.deepEqual(pieces("a\n \n\t\n  \nb"), [{ text: "a" }, { blank: 3 }, { text: "b" }]);
  assert.deepEqual(pieces("a\n\nb"), [{ text: "a\n\nb" }]);
  assert.equal(size("x".repeat(65536)), "1 line, 65536 characters");
  assert.equal(size("ls"), undefined);
});

// No box of its own that scrolls: Allow comes after the whole input.
test("a card's input is not clipped", () => {
  const css = readFileSync("src/phone/cards/cards.css", "utf8");
  const rule = /\.req-body\s*\{([^}]*)\}/.exec(css)![1]!;
  assert.doesNotMatch(rule, /max-height|overflow:|height:/);
});

test("a card too large to show whole offers no Allow", () => {
  for (const r of [
    request({ toolName: "Bash", toolInput: { command: "echo" }, truncated: true }),
    request({ kind: "plan", toolName: "ExitPlanMode", toolInput: { plan: "1." }, truncated: true }),
    request({ kind: "question", toolName: "AskUserQuestion", toolInput: {}, truncated: true }),
  ]) {
    const c = card(r);
    assert.equal(c.canAllow, false);
    assert.ok(c.note);
  }
});

test("text cannot hide or reorder itself on a card", () => {
  assert.equal(visible("rm \u202e x\r\u001b[2K\n\tok"), "rm \\u{202e} x\\u{d}\\u{1b}[2K\n\tok");
});

test("only one single-choice question gets buttons", () => {
  const one = { question: "When?", options: [{ label: "Now", description: "d" }, { label: "Later" }] };
  const ask = (questions: unknown[]) => card(request({ kind: "question", toolName: "AskUserQuestion", toolInput: { questions } }));
  assert.deepEqual(ask([one]).question!.choices.map((c) => c.value), ["Now", "Later"]);
  assert.equal(ask([{ ...one, multiSelect: true }]).question, undefined);
  assert.equal(ask([one, one]).question, undefined);
  // One question with one answer also takes an answer of one's own, with choices or none.
  assert.ok(ask([one]).own && ask([{ question: "Name?", options: [] }]).own);
  assert.ok(!ask([{ ...one, multiSelect: true }]).own && !ask([one, one]).own);
});

test("the answer buttons are held when a card changes height", () => {
  const a = request({ id: "a" });
  const b = request({ id: "b" });
  assert.notEqual(layoutKey([a, b]), layoutKey([{ ...a, outcome: "sent" }, b]));
  assert.notEqual(layoutKey([a, b]), layoutKey([b]));
  assert.equal(layoutKey([a, b]), layoutKey([{ ...a }, b]));
});

test("the dialog's choices are read from the terminal, or not at all", () => {
  const screen = [
    "│ Edit file                     │",
    "│ 1. not a choice               │",
    "│ Do you want to make this edit to submit.ts? │",
    "│ ❯ 1. Yes                      │",
    "│   2. Yes, allow all edits during this session (shift+tab) │",
    "│   3. No, and tell Claude what to do differently (esc)     │",
    "",
  ];
  assert.deepEqual(dialogChoices(screen).map((c) => c.key), ["1", "2", "3"]);
  assert.deepEqual(dialogChoices(["1. one", "2. two"]), []);
});

test("a screen keeps the requests it has seen", () => {
  const list = [request({ id: "a", outcome: "confirmed" }), request({ id: "b" }), request({ id: "c", outcome: "expired" }), request({ id: "d", sessionId: "s2" })];
  assert.deepEqual(shown(list, "s1", new Set(["c"])).map((r) => r.id), ["b", "c"]);
});

test("an answer is never called approved", () => {
  const mine = { decision: "allow" as const, at: "11:24:06" };
  const sent = settled(request({ outcome: "sent" }), "Edit x", mine)!;
  assert.equal(sent.heading, "Sent 11:24:06");
  assert.doesNotMatch(sent.lines.join(" "), /approved/i);
  const done = settled(request({ outcome: "confirmed" }), "Edit x", mine, "11:24:07")!;
  assert.deepEqual(done.lines, ["Edit x ran."]);
  assert.doesNotMatch(done.lines.join(" "), /approved/i);
  assert.equal(settled(request({}), "x", undefined), undefined);
  assert.match(settled(request({ outcome: "unused" }), "x", mine)!.lines[0]!, /not used/);
});

test("an outcome nobody knows is not called confirmed", () => {
  const s = settled(request({ outcome: "unknown" }), "Bash", { decision: "allow", at: "11:00:00" }, undefined)!;
  assert.equal(s.tone, "closed");
  assert.match(s.lines.join(" "), /see what happened/);
});

test("a card left past the hold says it timed out and what Claude was told", () => {
  const s = settled(request({ outcome: "timedOut" }), "Bash: go test ./...", undefined)!;
  assert.equal(s.heading, "Timed out");
  assert.match(s.lines.join(" "), /10 minutes: Bash: go test \.\/\.\.\./);
  assert.match(s.lines.join(" "), /still asking in the terminal/);
  assert.equal(s.tone, "closed");
  // A session that ended or restarted is not said to be still asking.
  const gone = settled(request({ outcome: "expired" }), "x", undefined)!;
  assert.doesNotMatch(gone.lines.join(" "), /still/);
});

// A dismissed question or plan is not something Claude would run.
test("a denial in flight says what Claude does without it", () => {
  const deny = { decision: "deny" as const, at: "11:24:06" };
  const dismiss = { decision: "dismiss" as const, at: "11:24:06" };
  assert.match(settled(request({ outcome: "deniedSent" }), "Edit x", deny)!.lines[1]!, /does not run it/);
  const q = settled(request({ outcome: "deniedSent", kind: "question" }), "x", dismiss)!;
  assert.deepEqual(q.lines, ["Dismiss: the question", "If it arrives in time, Claude carries on without it."]);
});

test("a plan that came without its text says where to read it", () => {
  const c = card(request({ kind: "plan", toolName: "ExitPlanMode", toolInput: {} }));
  assert.equal(c.note, "This plan cannot be shown here. Read it in the terminal, or reject it.");
});
