import { test } from "node:test";
import assert from "node:assert/strict";
import { withDetail } from "../src/app/text.ts";

test("what git said is shown once", () => {
  // The host's message is "git <command>: " and the first lines of what git
  // wrote; its detail is all of it.
  const said = "On branch work\nnothing to commit, working tree clean";
  assert.equal(withDetail({ message: "git commit: " + said, detail: said }), "git commit: " + said);
});

test("detail the message does not hold is kept", () => {
  const detail = "error: failed to push\nhint: pull first\nremote: line 8";
  assert.equal(
    withDetail({ message: "git push: error: failed to push", detail }),
    "git push: error: failed to push\nhint: pull first\nremote: line 8",
  );
  assert.equal(withDetail({ message: "git status failed", detail: "fatal: bad object" }), "git status failed\nfatal: bad object");
  assert.equal(withDetail({ message: "no such branch" }), "no such branch");
});
