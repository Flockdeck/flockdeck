import { test } from "node:test";
import assert from "node:assert/strict";
import { createNav, tabs } from "../src/phone/app/nav.ts";
import type { Session } from "../../proto/ts/proto.ts";
import { roster } from "../src/phone/sessions/groups.ts";
import { startBlocked, suggestBranch } from "../src/phone/start/rules.ts";
import { keyData, keys, sayData } from "../src/phone/term/keys.ts";

test("the phone has five tabs and starts on Sessions", () => {
  assert.deepEqual([...tabs], ["sessions", "start", "review", "files", "more"]);
  assert.deepEqual(createNav().get(), { tab: "sessions", screen: undefined });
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

test("the key row sends what a keyboard sends", () => {
  assert.deepEqual(keys.map((k) => k.data), ["\x1b", "\t", "\x1b[Z", "\x1b[A", "\x1b[B", "\x1b[D", "\x1b[C", "\r", "\x03"]);
  assert.equal(keyData("\x1b[A", true), "\x1bOA");
  assert.equal(keyData("\x1b[Z", true), "\x1b[Z");
});

test("said text is followed by Enter, and cannot end its own paste", () => {
  assert.deepEqual(sayData("hi", false), ["hi", "\r"]);
  assert.deepEqual(sayData("a\x1b[201~\nb", true), ["\x1b[200~a\rb\x1b[201~", "\r"]);
});

test("Start is held while a photo uploads", () => {
  const ready = { readOnly: false, projectId: "p1", uploading: false, branchError: undefined };
  assert.equal(startBlocked(ready), undefined);
  assert.match(startBlocked({ ...ready, uploading: true })!, /upload/);
  assert.ok(startBlocked({ ...ready, projectId: undefined }));
  assert.equal(suggestBranch("The error on the checkout page is cut off!"), "the-error-on-the-checkout");
});
