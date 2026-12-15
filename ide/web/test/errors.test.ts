// How a failed call reads to the person.
import { test } from "node:test";
import assert from "node:assert/strict";
import { errorText } from "../src/app/errors.ts";
import { HostError } from "../src/net/transport.ts";

test("a Watch device's refusal and a host fault say what happened; any other host message shows as a sentence", () => {
  const cases: [unknown, string][] = [
    [new HostError("forbidden", "role watch may not call keys.set"), "Only an Owner device can do this"],
    [new HostError("forbidden", "this device can only watch"), "Only an Owner device can do this"],
    // An Owner device refused something only the computer may do is told that, not that it can only watch,
    // and which computer: from a phone or another desktop, "this computer" would be its own.
    [new HostError("forbidden", "this can only be done on this computer"), "Only a window on build-01 itself can do this"],
    [new HostError("forbidden", "pairing by email can be turned on only at the machine itself"), "Pairing by email can be turned on only at the machine itself"],
    // A fault says what to do next, and the id to find it by in the log.
    [new HostError("internal", "panic", "a1b2c3d4"), "Something went wrong on build-01. Try again. If it happens again, the Flockdeck log, under Settings, Help and logs, has error a1b2c3d4"],
    [new HostError("internal", "panic"), "Something went wrong on build-01. Try again. If it happens again, the Flockdeck log, under Settings, Help and logs, says what failed"],
    [new HostError("conflict", "The branch moved"), "The branch moved"],
    // Log-style and sentence-style host messages read the same.
    [new HostError("not_found", "that session is gone"), "That session is gone"],
    [new HostError("invalid", "The desktop name is taken."), "The desktop name is taken"],
    [new Error("Notifications are blocked."), "Notifications are blocked."],
  ];
  for (const [e, text] of cases) assert.equal(errorText(e, "build-01"), text);
});

test("a refusal is known by its reason from a host of minor 18, and by its words from an older one", () => {
  // The reason decides, whatever the words: a host may reword its messages.
  assert.equal(errorText(new HostError("forbidden", "reworded", undefined, "watch_only"), "build-01"), "Only an Owner device can do this");
  assert.equal(errorText(new HostError("forbidden", "this can only be done on the machine itself", undefined, "at_machine"), "build-01"), "Only a window on build-01 itself can do this");
  // A reason given is believed: words that once meant Watch do not, beside another reason.
  assert.equal(errorText(new HostError("forbidden", "cannot watch that", undefined, "at_machine"), "build-01"), "Only a window on build-01 itself can do this");
  // Before 18, the words.
  assert.equal(errorText(new HostError("forbidden", "this can only be done on this computer"), "build-01"), "Only a window on build-01 itself can do this");
});
