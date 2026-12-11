// What v1.0.11 added at the desk, on the phone and for each role, as the
// remote parity rule asks: the same actions behind the same gates.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { methodRoles } from "../../proto/ts/proto.ts";
import { Search } from "../src/phone/files/Search.tsx";
import { Review } from "../src/phone/review/Review.tsx";
import { SessionBranch } from "../src/sessions/SessionTab.tsx";
import { mount, settled, until, window } from "./dom.ts";

test("the phone's search takes the project's file mask, and shows file names spelled out", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "needle\n", "b‮.md": "needle\n" });
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => !!app.state.projects);
  app.store.set({ projectId: p.id });
  let query = "";
  const draw = () => h(App.Provider, { value: app }, h(Search, { query, onQuery: () => {}, onOpen: () => {} }));
  const view = await mount(draw());
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("b\\u{202e}.md"));
  const mask = view.root.querySelector<HTMLInputElement>("input[aria-label='File mask']")!;
  assert.ok(mask, "the phone has the desk's mask field");
  await settled(() => {
    mask.value = "*.ts";
    mask.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  query = "needle";
  await view.unmount();
  const again = await mount(draw());
  t.after(() => again.unmount());
  await until(() => host.calls.some((c) => c.method === "files.search" && c.params.query === "needle"));
  assert.equal(host.calls.findLast((c) => c.method === "files.search")!.params.mask, "*.ts");
});

test("a watching device's branch summary offers neither the diff nor the merge, which are an owner's", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.role = "watch";
  const s = host.addSession(p.id, "Fixes", { checkout: "/work/orchard-wt/side" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.sessions);
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(SessionBranch, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".branch-summary"));
  const labels = [...view.root.querySelectorAll("button")].map((b) => b.textContent);
  assert.equal(labels.includes("Branch diff"), false);
  assert.equal(labels.includes("Merge..."), false);
});

test("the phone names the branches that can land first, as Worktrees does", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.ts": "a" });
  host.worktrees.push({ path: "/o-wt/alpha", branch: "alpha", ahead: 1 }, { path: "/o-wt/beta", branch: "beta", ahead: 1 });
  host.order = [
    { path: "/o-wt/alpha", clean: true, breaks: [{ path: "/o-wt/beta", files: ["shared.txt"] }] },
    { path: "/o-wt/beta", clean: true },
  ];
  const app = new Controller(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, h(Review, { onOpen: () => undefined })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".phone-tree").length === 2);
  assert.match(view.root.textContent!, /Can land first, breaking no other branch: beta\./);
});

// A remote desk is this window through the relay: the host gates each call
// by the device's role from this table alone, as at the machine. Changing a
// role changes who can do the action, on every device at once.
test("each host method a v1.0.11 action calls needs the same role from every device", () => {
  const used = {
    // Read by a watcher too.
    "vcs.branchSummary": "watch",
    "checks.get": "watch",
    "vcs.branches": "watch",
    "files.search": "watch",
    // An owner's.
    "vcs.worktrees.list": "owner",
    "vcs.worktrees.create": "owner",
    "vcs.worktrees.remove": "owner",
    "vcs.worktrees.ignored": "owner",
    "vcs.worktrees.prune": "owner",
    "vcs.integrate": "owner",
    "vcs.mergePreview": "owner",
    "vcs.merge": "owner",
    "vcs.undoHunk": "owner",
    "vcs.resolve": "owner",
    "review.markSent": "owner",
    "review.resolveComments": "owner",
    "files.replace": "owner",
  } as const;
  assert.deepEqual(Object.fromEntries(Object.keys(used).map((m) => [m, methodRoles[m as keyof typeof methodRoles]])), used);
});
