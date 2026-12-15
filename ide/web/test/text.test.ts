import { test } from "node:test";
import assert from "node:assert/strict";
import { versionName } from "../src/app/text.ts";
import { withDetail } from "../src/app/errors.ts";

test("what git said is shown once", () => {
  // The host's message is "git <command>: " and the first lines of what git
  // wrote; its detail is all of it.
  const said = "On branch work\nnothing to commit, working tree clean";
  assert.equal(withDetail({ message: "git commit: " + said, detail: said }, "home"), "git commit: " + said);
});

test("detail the message does not hold is kept", () => {
  const detail = "error: failed to push\nhint: pull first\nremote: line 8";
  assert.equal(
    withDetail({ message: "git push: error: failed to push", detail }, "home"),
    "git push: error: failed to push\nhint: pull first\nremote: line 8",
  );
  assert.equal(withDetail({ message: "git status failed", detail: "fatal: bad object" }, "home"), "git status failed\nfatal: bad object");
  assert.equal(withDetail({ message: "no such branch" }, "home"), "no such branch");
});

test("a fault on the host says what to do and names the log's error once, never as a bare id under a log line", () => {
  assert.equal(
    withDetail({ code: "internal", message: "something went wrong", detail: "ab12cd34" }, "home"),
    "Something went wrong on home. Try again. If it happens again, the Flockdeck log, under Settings, Help and logs, has error ab12cd34",
  );
  // A program's output under a refusal stays, after the message made a sentence.
  assert.equal(withDetail({ code: "claude", message: "Claude could not be started", detail: "exit status 1" }, "home"), "Claude could not be started\nexit status 1");
});

test("releases are named the same way, whichever tag they have", () => {
  // vX.Y.Z from 1.0.0 on and ide-vX.Y.Z before: the list of versions shows both.
  assert.deepEqual(["v1.0.1", "ide-v0.1.3", "dev"].map(versionName), ["1.0.1", "0.1.3", "dev"]);
});
