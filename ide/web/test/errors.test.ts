// How a failed call reads to the person.
import { test } from "node:test";
import assert from "node:assert/strict";
import { errorText } from "../src/app/errors.ts";
import { HostError } from "../src/net/transport.ts";

test("a Watch device's refusal and a host fault say what happened; any other host message shows as a sentence", () => {
  const cases: [unknown, string][] = [
    [new HostError("forbidden", "role watch may not call keys.set"), "Only an Owner device can do this"],
    [new HostError("forbidden", "this device can only watch"), "Only an Owner device can do this"],
    // An Owner device refused something only the computer may do is told that, not that it can only watch.
    [new HostError("forbidden", "this can only be done on this computer"), "This can only be done on this computer"],
    [new HostError("forbidden", "pairing by email can be turned on only at this computer"), "Pairing by email can be turned on only at this computer"],
    [new HostError("internal", "panic", "disk full"), "Something went wrong on build-01 (disk full)"],
    [new HostError("internal", "panic"), "Something went wrong on build-01"],
    [new HostError("conflict", "The branch moved"), "The branch moved"],
    // Log-style and sentence-style host messages read the same.
    [new HostError("not_found", "that session is gone"), "That session is gone"],
    [new HostError("invalid", "The desktop name is taken."), "The desktop name is taken"],
    [new Error("Notifications are blocked."), "Notifications are blocked."],
  ];
  for (const [e, text] of cases) assert.equal(errorText(e, "build-01"), text);
});
