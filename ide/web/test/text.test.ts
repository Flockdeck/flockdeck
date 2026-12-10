import { test } from "node:test";
import assert from "node:assert/strict";
import { versionName, withDetail } from "../src/app/text.ts";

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

test("releases are named the same way, whichever tag they have", () => {
  // vX.Y.Z from 1.0.0 on and ide-vX.Y.Z before: the list of versions shows both.
  assert.deepEqual(["v1.0.1", "ide-v0.1.3", "dev"].map(versionName), ["1.0.1", "0.1.3", "dev"]);
});
