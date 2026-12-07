import { test } from "node:test";
import assert from "node:assert/strict";
import { Controller, memoryStorage, signInCommand } from "../src/app/controller.ts";
import { emptyLayout, openTab } from "../src/app/layout.ts";
import { setupStep } from "../src/claude/setup.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";

const settle = () => new Promise((r) => setTimeout(r, 30));

test("signing in needs no project, and closing the tab ends its terminal", async () => {
  const host = new FakeHost();
  const app = new Controller(createClient(host.connect), memoryStorage());
  await settle();
  await app.signIn();
  await settle();
  const kinds = app.state.layout.groups.flatMap((g) => g.tabs.map((t) => t.kind)).sort();
  assert.deepEqual(kinds, ["signin", "signinHelp"]);
  const term = host.terminals.get(app.state.signinTerm!)!;
  assert.equal(term.input, signInCommand + "\r");
  await app.signIn(); // a second time opens no second terminal
  assert.equal(host.terminals.size, 1);
  app.close("signin");
  await settle();
  assert.equal(host.terminals.size, 0);

  // The dock has a shell with no project too, and finds it again.
  await app.toggleDock();
  assert.equal(app.state.dockTerms.length, 1);
  await app.reload();
  assert.equal(app.state.dockTerms.length, 1);
  app.dispose();
  app.transport.close();
});

test("h-signin: a remote window signing in is on the last step of setup", () => {
  const signingIn = openTab(openTab(emptyLayout(), { kind: "signinHelp" }), { kind: "signin" });
  assert.equal(setupStep(true, signingIn), "Setup: step 5 of 5");
  // On the machine itself there was no shell setup to count.
  assert.equal(setupStep(false, signingIn), undefined);
  // "Done, open a project" closes the tab, and setup is over.
  assert.equal(setupStep(true, openTab(emptyLayout(), { kind: "projects" })), undefined);
  assert.equal(setupStep(true, emptyLayout()), undefined);
});
