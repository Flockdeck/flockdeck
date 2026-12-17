// What a git action's failure says: the cause in plain words with the next
// step, above git's own words, wherever a git failure is shown.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { ChangesTool } from "../src/changes/Changes.tsx";
import { gitFailure } from "../src/changes/GitFailure.tsx";
import { Review as PhoneReview } from "../src/phone/review/Review.tsx";
import { fakeDesk } from "./fakedesk.ts";
import { mount, until } from "./dom.ts";

// As git words them, from the first lines of each failure.
const said = {
  identity: "git commit: Author identity unknown\n*** Please tell me who you are.\nRun\n  git config --global user.email \"you@example.com\"",
  noName: "fatal: empty ident name (for <a@b.c>) not allowed",
  signing: "error: gpg failed to sign the data\nfatal: failed to write commit object",
  noGpg: "error: cannot run gpg: No such file or directory\nfatal: failed to write commit object",
  lock: "fatal: Unable to create '/work/orchard/.git/index.lock': File exists.\n\nAnother git process seems to be running in this repository",
  detached: "fatal: You are not currently on a branch.\nTo push the history leading to the current (detached HEAD)",
  overwritten: "error: Your local changes to the following files would be overwritten by merge:\n\ta.txt\nPlease commit your changes or stash them before you merge.",
  refused: "To github.com:o/r.git\n ! [remote rejected] main -> main (protected branch hook declined)\nerror: failed to push some refs",
  declined: " ! [remote rejected] main -> main (pre-receive hook declined)",
  behind: " ! [rejected]        main -> main (fetch first)\nerror: failed to push some refs",
  signIn: "fatal: Authentication failed for 'https://example.com/o/r.git/'",
};

test("a git failure is said in plain words with what to do, for each cause git's words show", () => {
  const wants: Record<keyof typeof said, RegExp> = {
    identity: /^Git does not know whose name to put on the commit\. Set it with git config --global user\.name and user\.email/,
    noName: /^Git does not know whose name/,
    signing: /^Git could not sign the commit\./,
    noGpg: /^Git could not sign the commit\./,
    lock: /^Another git program is working in this repository\. Wait for it to finish/,
    detached: /^This checkout is on a commit, not a branch\. Make a branch here from Branches/,
    overwritten: /^Your uncommitted changes touch files the pull would change\. Commit or shelve them/,
    refused: /^The remote refused the push by its own rules/,
    declined: /^The remote refused the push by its own rules/,
    behind: /^The remote has commits you do not have/,
    signIn: /^Git could not sign in to the remote/,
  };
  for (const [k, text] of Object.entries(said)) assert.match(gitFailure(text) ?? "", wants[k as keyof typeof said], k);
  // What it cannot place is left to git's own words.
  assert.equal(gitFailure("error: pathspec 'x' did not match any file(s) known to git"), undefined);
});

test("Changes and the phone's Review say what a git failure means above git's own words", { timeout: 20000 }, async (t) => {
  const x = await fakeDesk();
  t.after(x.done);
  await x.app.refreshStatus();
  for (const view of [await mount(h(App.Provider, { value: x.app }, h(ChangesTool, {}))), await mount(h(App.Provider, { value: x.app }, h(PhoneReview, { onOpen: () => {} })))]) {
    t.after(() => view.unmount());
    x.app.store.set({ gitError: said.identity });
    await until(() => !!view.root.querySelector("[role=alert] pre"));
    const alert = view.root.querySelector("[role=alert] pre")!.closest("[role=alert]")!;
    assert.match(alert.querySelector("p")?.textContent ?? "", /^Git does not know whose name to put on the commit/);
    assert.ok(alert.querySelector("pre")?.textContent === said.identity, "git's own words are kept below");
    x.app.store.set({ gitError: undefined });
  }
});
