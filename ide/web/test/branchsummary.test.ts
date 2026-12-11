import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { EditorArea } from "../src/app/EditorArea.tsx";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { PhoneShell } from "../src/phone/app/PhoneShell.tsx";
import { sessionMenu } from "../src/sessions/actions.ts";
import { BranchSummaryView } from "../src/review/BranchSummary.tsx";
import { button, mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const checkout = "/work/orchard-wt/side";

function setup() {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Fixes", { checkout });
  host.summary.commits[1]!.subject = "Read‮ the field";
  return { host, p, s };
}

test("from a session's menu, its branch's commits, files and checks open in a tab, a step from its diff", { timeout: 20000 }, async (t) => {
  const { host, p, s } = setup();
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions);
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(EditorArea, {})));
  t.after(() => view.unmount());
  await settled(() => sessionMenu(app, app.state.sessions!.find((x) => x.id === s.id)!).find((m) => m.label === "What it did on its branch")!.run());
  const text = () => view.root.textContent ?? "";
  await until(() => /Return the failing field/.test(text()) && /No checks for this project/.test(text()));
  assert.match(text(), /2 commits on side that main does not have/);
  assert.match(text(), /Read\\u\{202e\} the field/);
  assert.match(text(), /src\/field\.ts\+12 −3/);
  await settled(() => button(view.root, "Branch diff").click());
  assert.equal(app.state.checkout, checkout);
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "review" && x.checkout === checkout)));
});

test("on the phone, a session row's Branch shows the same summary, and Review goes to that folder's review", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const { host } = setup();
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { onFullIde: () => {} })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector('[aria-label="What Fixes did on its branch"]'));
  await settled(() => (view.root.querySelector('[aria-label="What Fixes did on its branch"]') as HTMLButtonElement).click());
  await until(() => /2 commits on side/.test(view.root.textContent!));
  assert.equal(view.root.querySelector("h1")?.textContent, "Fixes on its branch");
  // Its sections are the next level down from the screen's title, with none skipped.
  assert.deepEqual([...view.root.querySelectorAll(".branch-summary h2")].map((e) => e.textContent), ["Commits", "Files", "Checks"]);
  await settled(() => button(view.root, "Review").click());
  await until(() => view.root.querySelector('.phone-tabs [aria-current="page"]')?.textContent === "Review");
  assert.equal(app.state.checkout, checkout);
});

test("a summary of a session in another project reads again when that project's own branch moves", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const open = host.addProject("orchard", "/work/orchard");
  const other = host.addProject("grove", "/work/grove");
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.projects);
  app.store.set({ projectId: open.id });
  const view = await mount(h(App.Provider, { value: app }, h(BranchSummaryView, { projectId: other.id, checkout: "/work/grove-wt/side", links: [], level: 3 })));
  t.after(() => view.unmount());
  const reads = () => host.calls.filter((c) => c.method === "vcs.branchSummary").length;
  await until(() => reads() === 1);
  // A commit on grove's own branch, named by its folder: what the branch merges into moved.
  host.emit("vcs.changed", { projectId: other.id, checkout: "/work/grove" });
  await until(() => reads() === 2);
});
