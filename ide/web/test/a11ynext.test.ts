// Where the focus goes, and what is announced, for what v1.0.11 added.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Trees } from "../src/trees/Trees.tsx";
import { button, mount, settled, until } from "./dom.ts";

async function treesPage(t: { after: (f: () => unknown) => void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.worktrees.push({ path: "/work/orchard-wt/moves", branch: "moves", merged: true }, { path: "/work/orchard-wt/next", branch: "next", ahead: 1 });
  host.branches.push("moves", "next");
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.projects);
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, [h(Trees, {}), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => host.calls.some((c) => c.method === "vcs.branches") && view.root.textContent!.includes("moves"));
  await settled();
  const row = (branch: string) => [...view.root.querySelectorAll<HTMLElement>("tbody tr")].find((e) => e.textContent!.includes(branch));
  const dialog = () => view.root.querySelector<HTMLElement>("[role=dialog]");
  return { host, app, view, row, dialog };
}

test("removing a worktree from its row's button gives the focus to the next control, not the page", { timeout: 20000 }, async (t) => {
  const { view, row, dialog } = await treesPage(t);
  const remove = button(row("moves")!, "Remove...");
  remove.focus();
  await settled(() => remove.click());
  await until(() => !!dialog());
  await settled(() => button(dialog()!, "Remove with branch").click());
  await until(() => !row("moves") && !dialog());
  const doc = view.root.ownerDocument;
  await until(() => doc.activeElement !== doc.body);
  assert.ok(row("next")!.contains(doc.activeElement), "the focus went to the next row");
});

test("removing a worktree and making one, from its button or Enter in the name, say so when done", { timeout: 20000 }, async (t) => {
  const { app, view, row, dialog } = await treesPage(t);
  const said = () => (app.state.toast as { text?: string } | undefined)?.text ?? "";
  await settled(() => button(row("moves")!, "Remove...").click());
  await until(() => !!dialog());
  await settled(() => button(dialog()!, "Remove with branch").click());
  await until(() => said() === "Removed moves and its branch moves.");
  const field = view.root.querySelector<HTMLInputElement>("input[aria-label='New branch name']")!;
  await settled(() => {
    field.value = "docs";
    field.dispatchEvent(new (view.root.ownerDocument.defaultView as unknown as typeof globalThis).Event("input", { bubbles: true }));
  });
  await settled(() => button(view.root, "Create worktree").click());
  await until(() => said() === "Made a worktree on the new branch docs.");
  // Enter in the field sends its form.
  await settled(() => {
    field.value = "notes";
    field.dispatchEvent(new (view.root.ownerDocument.defaultView as unknown as typeof globalThis).Event("input", { bubbles: true }));
  });
  await settled(() => field.form!.requestSubmit());
  await until(() => said() === "Made a worktree on the new branch notes.");
});
