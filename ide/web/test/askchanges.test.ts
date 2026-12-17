// Asking the session that made a branch for changes, from its merge card.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { Session } from "../../proto/ts/proto.ts";
import { deskController } from "./deskapp.ts";
import { App, isMac } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { MergeCard } from "../src/review/merge/MergeCard.tsx";
import { askTarget, whyNotAsk } from "../src/review/model.ts";
import { askText } from "../src/sessions/model.ts";
import { button, mount, settled, until } from "./dom.ts";

const s = (id: string, extra: Partial<Session>) => ({ id, projectId: "p", name: id, checkout: "/w/fix", state: "idle", ...extra }) as Session;

test("changes are asked of the helper running in the worktree, before anyone else there", () => {
  const parent = s("lead", { checkout: "/o" });
  const user = s("mine", {});
  const helper = s("helper", { parentId: "lead" });
  const old = s("old", { state: "exited" });
  assert.equal(askTarget([parent, user, helper, old], "p", "/w/fix"), helper);
  assert.equal(askTarget([parent, user, old], "p", "/w/fix"), user);
  assert.equal(askTarget([old], "p", "/w/fix"), old);
  assert.equal(askTarget([parent], "p", "/w/fix"), undefined);
  assert.equal(whyNotAsk(undefined), "No session works in this worktree");
  assert.equal(whyNotAsk({ name: "old", ended: true }), "old has ended. Resume it to ask for changes");
  assert.equal(whyNotAsk({ name: "helper", ended: false }), undefined);
  // A prompt the user queued already is kept, the request after it.
  assert.equal(askText("Also run the tests", " Rename the flag \n"), "Also run the tests\n\nRename the flag");
  assert.equal(askText(undefined, "Rename the flag"), "Rename the flag");
});

test("Ask for changes on a merge card queues the request for the helper", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "a\n" });
  const helper = host.addSession(p.id, "fix-flag", { checkout: "/w/fix", parentId: "lead", state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object" && (app.state.sessions?.length ?? 0) > 0);
  const view = await mount(h(App.Provider, { value: app }, h(MergeCard, { checkout: "/w/fix" })));
  t.after(() => view.unmount());
  await until(() => /Merge \S+ into main/.test(view.root.textContent!));
  await settled(() => button(view.root, "Ask for changes...").click());
  const box = view.root.querySelector<HTMLTextAreaElement>(".ask-changes textarea")!;
  await settled(() => {
    box.value = "Keep the old flag name as an alias";
    box.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await settled(() => button(view.root, "Send").click());
  await until(() => host.calls.some((c) => c.method === "sessions.queue"));
  assert.deepEqual(host.calls.find((c) => c.method === "sessions.queue")!.params, { id: helper.id, text: "Keep the old flag name as an alias", was: "" });
  await until(() => view.root.querySelector(".ask-changes") === null);
});

test("on the Confirm merge page, Ctrl+Enter in Ask for changes sends it, and does not open the merge", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "a\n" });
  const helper = host.addSession(p.id, "fix-flag", { checkout: "/w/fix", parentId: "lead", state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object" && (app.state.sessions?.length ?? 0) > 0);
  const view = await mount(h(App.Provider, { value: app }, h("div", { class: "page" }, h(MergeCard, { checkout: "/w/fix", mergeKey: true }))));
  t.after(() => view.unmount());
  await until(() => /Merge \S+ into main/.test(view.root.textContent!));
  await settled(() => button(view.root, "Ask for changes...").click());
  assert.match(view.root.querySelector(".ask-changes")!.textContent!, /(Ctrl|Cmd)\+Enter sends it/);
  const box = view.root.querySelector<HTMLTextAreaElement>(".ask-changes textarea")!;
  await settled(() => {
    box.value = "Keep the old flag name as an alias";
    box.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  const mac = isMac();
  await settled(() => box.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", ctrlKey: !mac, metaKey: mac, bubbles: true, cancelable: true })));
  assert.equal(app.state.dialog, undefined, "the merge is not asked");
  await until(() => host.calls.some((c) => c.method === "sessions.queue"));
  assert.deepEqual(host.calls.find((c) => c.method === "sessions.queue")!.params, { id: helper.id, text: "Keep the old flag name as an alias", was: "" });
});

test("text half written in Ask for changes and New session is there again after the window starts again, and goes once sent", { timeout: 30000 }, async (t) => {
  const { NewSession } = await import("../src/sessions/new/NewSession.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "a\n" });
  host.addSession(p.id, "fix-flag", { checkout: "/w/fix", parentId: "lead", state: "working" });
  const storage = memoryStorage();
  const start = async () => {
    const app = deskController(createClient(host.connect), storage, 1400);
    t.after(() => app.dispose());
    await until(() => typeof app.state.status === "object" && (app.state.sessions?.length ?? 0) > 0);
    const view = await mount(h(App.Provider, { value: app }, [h(MergeCard, { checkout: "/w/fix" }), h(NewSession, { checkout: undefined })]));
    return { app, view };
  };
  const type = (box: HTMLTextAreaElement, text: string) =>
    settled(() => {
      box.value = text;
      box.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
    });
  const first = await start();
  await until(() => /Merge \S+ into main/.test(first.view.root.textContent!));
  await settled(() => button(first.view.root, "Ask for changes...").click());
  await type(first.view.root.querySelector<HTMLTextAreaElement>(".ask-changes textarea")!, "Keep the old flag");
  await type(first.view.root.querySelector<HTMLTextAreaElement>(".new-session textarea")!, "fix the flaky test");
  first.view.unmount();
  first.app.dispose();
  // The window starts again, as it does with its host.
  const again = await start();
  t.after(() => again.view.unmount());
  await until(() => !!again.view.root.querySelector(".ask-changes textarea"));
  assert.equal(again.view.root.querySelector<HTMLTextAreaElement>(".ask-changes textarea")!.value, "Keep the old flag");
  assert.equal(again.view.root.querySelector<HTMLTextAreaElement>(".new-session textarea")!.value, "fix the flaky test");
  await settled(() => again.view.root.querySelector<HTMLButtonElement>(".new-session button[type=submit]")!.click());
  await until(() => host.calls.some((c) => c.method === "sessions.start"));
  assert.equal(host.calls.find((c) => c.method === "sessions.start")!.params.prompt, "fix the flaky test");
  await until(() => storage.getItem(`flockdeck.draft.${again.app.machine}.start.${p.id}`) === null);
});
