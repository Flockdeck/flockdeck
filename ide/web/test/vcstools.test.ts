// Git tools of Changes and the log: undo the last commit, the log's filters
// and a folder's log, ignore, partial stash and stash to a branch, comparing
// the working tree with a branch, patches, and bisect.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { ChangesTool } from "../src/changes/Changes.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { button, mount, settled, window } from "./dom.ts";

after(() => window.happyDOM.close());

async function setup(t: { after(f: () => unknown): void }, files: Record<string, string> = { "a.txt": "a\n" }) {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard", files);
  const app = new Controller(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: project.id, checkout: "" });
  await app.refreshStatus();
  const view = await mount(h(App.Provider, { value: app }, [h(ChangesTool, {}), h(Dialogs, {})]));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await settled();
  return { host, app, view, projectId: project.id };
}

const sent = (host: FakeHost, method: string) => host.calls.filter((c) => c.method === method).map((c) => c.params);
const dialog = (root: HTMLElement) => root.querySelector<HTMLElement>('[role="dialog"]')!;

test("Undo last commit takes it off the branch, staged, and puts its message back", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t);
  host.headMessage = "Fix the parser\n\nIt dropped the last line.";
  host.headParents = ["b".repeat(40)];
  await settled(() => button(view.root, "Undo last commit...").click());
  assert.match(dialog(view.root).textContent!, /Undo "Fix the parser"\?/);
  await settled(() => button(dialog(view.root), "Undo commit").click());
  assert.deepEqual(sent(host, "vcs.reset").map((p) => [p.commit, p.mode, p.expectedHead]), [["b".repeat(40), "soft", host.head]]);
  assert.equal(app.state.commitMessage, "Fix the parser\n\nIt dropped the last line.");
});

test("Undo last commit is refused for the first commit and a merge", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t);
  for (const parents of [[], ["b".repeat(40), "c".repeat(40)]]) {
    host.headParents = parents;
    await settled(() => button(view.root, "Undo last commit...").click());
    assert.equal(app.state.dialog, undefined);
    assert.match(view.root.textContent!, parents.length ? /is a merge/ : /is the first one/);
  }
  assert.deepEqual(sent(host, "vcs.reset"), []);
});
