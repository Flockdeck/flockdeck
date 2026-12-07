import { test } from "node:test";
import assert from "node:assert/strict";
import { nameError, statusText, usedBy } from "../src/settings/claude/model.ts";

test("status, key names and the project a key is used by", () => {
  assert.equal(statusText({ installed: false }), "Not installed");
  assert.equal(statusText({ installed: true, version: "2.1.300", signedIn: false }), "2.1.300, signed out");
  assert.equal(statusText({ installed: true }), "sign-in unknown");
  assert.equal(nameError("ANTHROPIC_API_KEY"), undefined);
  assert.ok(nameError("PATH"));
  assert.equal(usedBy({ name: "x", projectId: "gone", masked: "" }, []), "a closed project");
});
