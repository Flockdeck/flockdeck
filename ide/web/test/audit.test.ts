import { test } from "node:test";
import assert from "node:assert/strict";
import { actions, matches, revocable, whatText, whenText } from "../src/settings/audit.ts";
import { AuditActions } from "../../proto/ts/proto.ts";

const line = { time: "2026-12-03T09:58:00Z", deviceId: "d1", action: "verify", target: "Phone", outcome: "ok" };

test("an audit line is said in words", () => {
  assert.equal(whatText(line), "Verified Phone");
  assert.equal(whatText({ ...line, action: "role", outcome: "owner" }), "Set Phone to Owner");
  assert.equal(whatText({ ...line, action: "refused", target: "term.write", outcome: "role_watch", count: 3 }), "Refused: term.write (role watch), 3 times");
});

test("the filter matches who and what", () => {
  assert.ok(matches(line, "Work laptop", "laptop"));
  assert.ok(matches(line, "Work laptop", "verified"));
  assert.ok(!matches(line, "Work laptop", "revoke"));
});

test("an older line shows its day", () => {
  const at = new Date(line.time);
  const text = whenText(line.time, new Date("2026-12-05T10:00:00Z"));
  assert.match(text, new RegExp(`\\b${at.getDate()}\\b`));
  assert.ok(text.includes(at.toLocaleDateString([], { month: "short" })), text);
});

test("a grant can be revoked from its line only when the name means one device", () => {
  const name = (d: { name?: string }) => d.name ?? "";
  const phone = { id: "d2", name: "Phone" } as never;
  assert.equal(revocable(line, [phone], name), phone);
  assert.equal(revocable(line, [phone, phone], name), undefined);
  assert.equal(revocable({ ...line, action: "connect" }, [phone], name), undefined);
});

test("merges and restarts are worded for people", () => {
  const e = (action: string, target: string) => whatText({ time: "", deviceId: "d", action, target, outcome: "ok" });
  assert.equal(e("merge", "3f9c1a2b44 into main"), "Merged commit 3f9c1a2 into main");
  assert.equal(e("restart", ""), "Restarted Flockdeck");
  assert.equal(e("key_set", "ANTHROPIC_API_KEY"), "Saved the API key ANTHROPIC_API_KEY");
  assert.equal(e("remove desktop", "lab-02"), "Removed lab-02 from the account");
  assert.equal(e("join code", ""), "Made a join code for another desktop");
});

test("the filters offer every action the host writes, and each line says it in words", () => {
  assert.deepEqual(actions.slice(1).map((a) => a.value), [...AuditActions]);
  assert.ok(actions.find((a) => a.value === "provider_set")?.label, "provider changes can be filtered for");
  // Each under its kind, as the host groups them; All events under none.
  assert.equal(actions[0]!.group, undefined);
  assert.equal(actions.find((a) => a.value === "provider_set")?.group, "Keys and providers");
  assert.equal(actions.find((a) => a.value === "pair")?.group, "Devices");
  assert.ok(actions.slice(1).every((a) => a.group), "every action has a kind");
  const e = (action: string, target: string) => whatText({ time: "", deviceId: "d", action, target, outcome: "ok" });
  assert.equal(e("provider_set", "Local"), "Saved the provider Local");
  assert.equal(e("provider_pull", "Local"), "Downloaded the model of Local");
  // A line from an older host keeps its own words.
  assert.equal(e("something new", "x"), "something new x");
});
