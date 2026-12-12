// The merge card's two ways in: a merge commit always, and a fast-forward
// when the base has not moved since the branch started.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { MergeCard } from "../src/review/merge/MergeCard.tsx";
import { button, mount, settled, until } from "./dom.ts";

async function card(t: { after(f: () => unknown): void }, fastForward: boolean, setUp: (host: FakeHost, projectId: string) => void = () => {}) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "a\n" });
  setUp(host, p.id);
  host.merge = { ...host.merge, ...(fastForward && { fastForward }) };
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: "/o-side" }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Merge into main"));
  await settled(() => button(view.root, "Merge...").click());
  return { host, view };
}

test("a branch on an unmoved base can be fast-forwarded from the merge dialog", { timeout: 20000 }, async (t) => {
  const { host, view } = await card(t, true);
  assert.match(view.root.textContent!, /main has not moved since the branch started/);
  await settled(() => button(view.root, "Fast-forward").click());
  await until(() => host.calls.some((c) => c.method === "vcs.merge"));
  assert.equal(host.calls.find((c) => c.method === "vcs.merge")!.params.fastForward, true);
  await until(() => view.root.textContent!.includes("main fast-forwarded to 3f9c1a2"));
});

test("a branch whose base moved offers only the merge commit", { timeout: 20000 }, async (t) => {
  const { host, view } = await card(t, false);
  assert.equal([...view.root.querySelectorAll("button")].some((b) => b.textContent === "Fast-forward"), false);
  await settled(() => button(view.root, "Merge").click());
  await until(() => host.calls.some((c) => c.method === "vcs.merge"));
  assert.equal(host.calls.find((c) => c.method === "vcs.merge")!.params.fastForward, undefined);
  await until(() => view.root.textContent!.includes("Merged as 9b01e44"));
});

test("once merged, Merge is no longer the main action, and the sessions still in the folder can be ended from the card", { timeout: 20000 }, async (t) => {
  const { host, view } = await card(t, false, (host, projectId) => {
    host.addSession(projectId, "Side work", { checkout: "/o-side", state: "idle", termId: "t1" });
    host.addSession(projectId, "Elsewhere", { checkout: "/o", state: "idle", termId: "t2" });
  });
  const merge = () => [...view.root.querySelectorAll<HTMLButtonElement>(".merge-card button")].find((b) => b.textContent === "Merge...")!;
  assert.ok(merge().classList.contains("btn-primary"), "Merge leads before the merge");
  assert.equal([...view.root.querySelectorAll("button")].some((b) => b.textContent === "End session..."), false);
  await settled(() => button(view.root, "Merge").click());
  await until(() => view.root.textContent!.includes("Merged as 9b01e44"));
  assert.ok(!merge().classList.contains("btn-primary"), "Merge no longer leads once merged");
  const endButton = [...view.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === "End session...")!;
  assert.equal(endButton.getAttribute("aria-label"), "End session Side work", "only the session in the merged folder");
  await settled(() => endButton.click());
  await until(() => view.root.textContent!.includes('End "Side work"?'));
  await settled(() => button(view.root, "End session").click());
  await until(() => host.calls.some((c) => c.method === "sessions.end"));
});
