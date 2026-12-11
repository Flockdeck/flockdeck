// How a failed call reads to the person.
import { test } from "node:test";
import assert from "node:assert/strict";
import { errorText } from "../src/app/errors.ts";
import { HostError } from "../src/net/transport.ts";

test("a refusal and a host fault say what happened; anything else shows its message", () => {
  const cases: [unknown, string][] = [
    [new HostError("forbidden", "role watch may not call keys.set"), "Only an owner device can do this"],
    [new HostError("internal", "panic", "disk full"), "Something went wrong on build-01 (disk full)"],
    [new HostError("internal", "panic"), "Something went wrong on build-01"],
    [new HostError("conflict", "The branch moved"), "The branch moved"],
    [new Error("Notifications are blocked."), "Notifications are blocked."],
  ];
  for (const [e, text] of cases) assert.equal(errorText(e, "build-01"), text);
});
