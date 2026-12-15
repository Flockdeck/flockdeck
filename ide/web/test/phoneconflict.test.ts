// A conflicted merge on the phone: each conflicted file from Review, its
// blocks one under another with Keep, and the desk's whole-file choices.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Review } from "../src/phone/review/Review.tsx";
import { button, mount, settled, until, isOff, window } from "./dom.ts";
import { underWayText } from "../src/phone/sessions/Roster.tsx";

async function phoneReview(t: { after(f: () => unknown): void }, files: Record<string, string>, conflicted: string, submodule = false) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", files);
  host.changes.set(p.id, [{ path: conflicted, index: "U", worktree: "U", conflict: true }]);
  if (submodule) host.submodules.add(conflicted);
  const app = new Controller(createClient(host.connect), memoryStorage(), 320);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => undefined }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  const has = (label: string) => [...view.root.querySelectorAll("button")].some((b) => b.textContent === label);
  await until(() => view.root.textContent!.includes("conflict"));
  await settled(() => view.root.querySelector<HTMLButtonElement>(".phone-change button[aria-expanded]")!.click());
  await settled(() => button(view.root, "Resolve conflict").click());
  return { host, app, view, has };
}

test("the phone resolves a text conflict block by block, then applies it and goes back to Review", { timeout: 20000 }, async (t) => {
  const file = "x\n<<<<<<< HEAD\nmine\n=======\nyours\n>>>>>>> other\ny\n<<<<<<< HEAD\nm2\n=======\nt2\n>>>>>>> other\n";
  const { host, app, view, has } = await phoneReview(t, { "b‮.txt": file }, "b‮.txt");
  await until(() => view.root.querySelectorAll(".conflict-sides").length === 2);
  assert.match(view.root.textContent!, /b\\u\{202e\}\.txt changed on both sides/);
  assert.ok(view.root.querySelector(".merge-pane") === null, "no merge editor at 320px");
  assert.match(view.root.textContent!, /To edit the result by hand, resolve it on a larger screen\./);
  await settled(() => view.root.querySelector<HTMLButtonElement>('[aria-label="Keep main for conflict 1"]')!.click());
  await until(() => view.root.querySelectorAll(".conflict-sides").length === 1);
  await settled(() => view.root.querySelector<HTMLButtonElement>('[aria-label="Keep both for conflict 1"]')!.click());
  const key = Object.keys(app.buffers.store.get().all)[0]!;
  assert.equal(app.buffers.get(key)!.text, "x\nmine\ny\nm2\nt2\n");
  await settled(() => button(view.root, "Apply").click());
  await until(() => host.calls.some((c) => c.method === "vcs.resolve"));
  assert.equal(host.calls.find((c) => c.method === "vcs.resolve")!.params.take, undefined);
  await until(() => has("Back to Review") === false && view.root.querySelector(".phone-change") !== null);
});

test("on the phone a submodule both sides moved keeps a side, with no Delete, as on the desk", { timeout: 20000 }, async (t) => {
  const { host, view, has } = await phoneReview(t, { "a.txt": "a\n" }, "mod", true);
  await until(() => /moved this submodule/.test(view.root.textContent!));
  assert.equal(has("Delete the file"), false);
  await settled(() => button(view.root, "Keep their side").click());
  await until(() => host.calls.some((c) => c.method === "vcs.resolve"));
  assert.equal(host.calls.find((c) => c.method === "vcs.resolve")!.params.take, "theirs");
});

test("a block whose sides git wrote unclearly sends the phone to a computer", { timeout: 20000 }, async (t) => {
  const file = "<<<<<<< HEAD\na\n=======\n=======\nb\n>>>>>>> other\n";
  const { view } = await phoneReview(t, { "c.txt": file }, "c.txt");
  await until(() => view.root.textContent!.includes("Conflict 1"));
  assert.match(view.root.textContent!, /Conflict 1: a line of ======= makes the sides unclear\. Resolve it on a larger screen\./);
});

test("a watching phone lists a conflicted file but offers no Resolve conflict", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "c.txt": "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> other\n" });
  host.changes.set(p.id, [{ path: "c.txt", index: "U", worktree: "U", conflict: true }]);
  host.role = "watch";
  const app = new Controller(createClient(host.connect), memoryStorage(), 320);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, h(Review, { onOpen: () => undefined })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelector(".phone-change button[aria-expanded]") !== null);
  await settled(() => view.root.querySelector<HTMLButtonElement>(".phone-change button[aria-expanded]")!.click());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Open file"));
  assert.equal([...view.root.querySelectorAll("button")].some((b) => b.textContent === "Resolve conflict"), false);
});

test("a merge that stops on a conflict opens the conflict on the phone, and back goes to Review", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "c.txt": "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> side\n" });
  host.worktrees.push({ path: "/o-wt/side", branch: "side", ahead: 1 });
  host.stopOn = ["c.txt"];
  const app = new Controller(createClient(host.connect), memoryStorage(), 320);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => undefined }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Merge..."));
  await settled(() => button(view.root, "Merge...").click());
  const dialog = () => view.root.querySelector<HTMLElement>('[role="dialog"]')!;
  await until(() => dialog() !== null);
  await settled(() => button(dialog(), "Merge").click());
  await until(() => view.root.querySelector(".conflict-phone .conflict-sides") !== null);
  assert.match(view.root.textContent!, /c\.txt changed on both sides/);
  await settled(() => button(view.root, "Back to Review").click());
  await until(() => view.root.querySelector(".conflict-phone") === null && view.root.querySelector(".phone-change") !== null);
});

test("a merge resolved to our side is committed or aborted from the phone's Review", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.txt": "a\n" });
  // Every conflict resolved with our side: nothing is listed, and the merge is still to commit.
  host.merging = "Merge branch 'side'";
  const app = new Controller(createClient(host.connect), memoryStorage(), 320);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => undefined }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => /Merge in progress/.test(view.root.textContent!));
  assert.doesNotMatch(view.root.textContent!, /No changes in/);
  const box = view.root.querySelector<HTMLTextAreaElement>('textarea[aria-label="Commit message"]');
  assert.ok(box, "the merge has a message box");
  await settled(() => {
    box.value = "Merge side";
    box.dispatchEvent(new InputEvent("input", { bubbles: true }));
  });
  assert.equal(isOff(button(view.root, "Commit")), false);

  await settled(() => button(view.root, "Abort merge").click());
  const dialog = view.root.querySelector<HTMLElement>('[role="dialog"]')!;
  await settled(() => button(dialog, "Abort merge").click());
  await until(() => host.calls.some((c) => c.method === "vcs.abort"));
  await until(() => !/Merge in progress/.test(view.root.textContent!));
});

test("a conflicted file on the phone says what the conflict is and where to resolve it, an Owner's or not", { timeout: 20000 }, async () => {
  for (const role of ["owner", "watch"] as const) {
    const host = new FakeHost();
    const p = host.addProject("orchard", "/o", { "a.txt": "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> side\n" });
    host.changes.set(p.id, [{ path: "a.txt", index: "U", worktree: "U", conflict: true }]);
    host.merging = "Merge branch 'side'";
    host.role = role;
    const app = new Controller(createClient(host.connect), memoryStorage(), 320);
    const view = await mount(h(App.Provider, { value: app }, [h(Review, { onOpen: () => undefined }), h(Dialogs, {})]));
    try {
      await until(() => !!view.root.querySelector(".phone-change button[aria-expanded]"));
      await settled(() => view.root.querySelector<HTMLButtonElement>(".phone-change button[aria-expanded]")!.click());
      await until(() => /so it has a conflict/.test(view.root.textContent!));
      assert.doesNotMatch(view.root.textContent!, /No differences to show/, role);
      assert.match(view.root.textContent!, role === "owner" ? /Resolve conflict keeps a side for each block/ : /An Owner device can resolve it, or you can at the machine/);
    } finally {
      await view.unmount();
      app.dispose();
    }
  }
});

test("the phone's home says a merge is stopped on conflicts, and a tap goes to Review to resolve it", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  t.after(() => window.happyDOM.setURL("http://localhost/"));
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "<<<<<<< HEAD\na\n=======\nb\n>>>>>>> side\n" });
  host.addSession(p.id, "Fixes", { state: "idle" });
  host.changes.set(p.id, [{ path: "a.txt", index: "U", worktree: "U", conflict: true }]);
  host.merging = "Merge branch 'side'";
  const app = new Controller(createClient(host.connect), memoryStorage(), 320);
  t.after(() => app.dispose());
  const { PhoneShell } = await import("../src/phone/app/PhoneShell.tsx");
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Merge in progress on main"));
  assert.match(view.root.textContent!, /1 file in conflict: resolve or abort in Review\./);
  const row = [...view.root.querySelectorAll<HTMLButtonElement>(".phone-row")].find((b) => b.textContent!.includes("Merge in progress"))!;
  await settled(() => row.click());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Abort merge"));
});

test("what the phone's home says of an operation under way, for an Owner and for a device that watches", () => {
  const status = (extra: object, conflicts: number) => ({
    checkout: { path: "/o", branch: "main", projectId: "p", dirty: true, ahead: 0, behind: 0 },
    head: "9b01e44",
    changes: Array.from({ length: conflicts }, (_, i) => ({ path: `f${i}`, index: "U", worktree: "U", conflict: true })),
    ...extra,
  }) as never;
  assert.equal(underWayText(status({}, 0), false), undefined);
  assert.deepEqual(underWayText(status({ operation: "rebase" }, 2), false), { title: "Rebase in progress on main", line: "2 files in conflict: resolve or abort in Review." });
  assert.deepEqual(underWayText(status({ merging: true }, 0), false), { title: "Merge in progress on main", line: "No conflicts are left: finish it in Review." });
  assert.equal(underWayText(status({ merging: true }, 1), true)!.line, "1 file in conflict. An Owner device can resolve it, or you can at the machine.");
  assert.equal(underWayText(status({ operation: "bisect" }, 0), false), undefined, "a bisect is not stopped on anything to resolve");
});
