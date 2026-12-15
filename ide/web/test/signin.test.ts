import { test } from "node:test";
import assert from "node:assert/strict";
import { signInCommand } from "../src/app/controller.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { emptyLayout } from "../src/app/layout.ts";
import { openTab } from "../src/app/tabMoves.ts";
import { setupStep } from "../src/claude/setup.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";

const settle = () => new Promise((r) => setTimeout(r, 30));

test("signing in needs no project, and closing the tab ends its terminal", async () => {
  const host = new FakeHost();
  const app = deskController(createClient(host.connect), memoryStorage());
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
  assert.equal(setupStep(true, signingIn), "Last setup step: sign in to Claude");
  // On the machine itself there was no shell setup to count.
  assert.equal(setupStep(false, signingIn), undefined);
  // Done closes the tab once signed in, and setup is over.
  assert.equal(setupStep(true, openTab(emptyLayout(), { kind: "projects" })), undefined);
  assert.equal(setupStep(true, emptyLayout()), undefined);
});

test("a sign-in terminal the host no longer has is forgotten on reconnect, and is not a dock shell", async () => {
  const host = new FakeHost();
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  await app.signIn();
  await settle();
  const id = app.state.signinTerm!;
  // With no project open, the dock lists the shells opened with none.
  await app.reload();
  await settle();
  assert.ok(!app.state.dockTerms.some((t) => t.id === id), "the sign-in terminal is not in the dock");
  // The host restarts: its terminals are gone.
  host.down = true;
  host.disconnect();
  host.terminals.clear();
  await settle();
  host.down = false;
  while (app.state.conn.status !== "connected") await settle();
  await settle();
  assert.equal(app.state.signinTerm, undefined);
  // Start sign-in opens a new one.
  await app.signIn();
  assert.ok(app.state.signinTerm && app.state.signinTerm !== id);
  app.dispose();
  app.transport.close();
});

// term.list failing inside the sign-in check stopped reload there, so the
// permission requests, the settings and the file tree were not read again.
test("a sign-in check that fails does not stop a reload", async () => {
  const host = new FakeHost();
  const app = deskController(createClient(host.connect), memoryStorage());
  await settle();
  await app.signIn();
  await settle();
  const id = app.state.signinTerm;
  assert.ok(id);
  host.failing.add("term.list");
  const tick = app.state.treeTick;
  host.calls.length = 0;
  await app.reload();
  await settle();
  assert.equal(app.state.signinTerm, id);
  assert.ok(host.calls.some((c) => c.method === "requests.list"), "requests were not listed");
  assert.ok(app.state.treeTick > tick, "the tree was not refreshed");
  app.dispose();
  app.transport.close();
});
