// What a view's menu offers for its row in hand is in the command box too,
// for every view that has a menu, through the one registry useMenu fills.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { CommandBox } from "../src/search/CommandBox.tsx";
import { viewMenuItems } from "../src/app/viewmenus.ts";
import { FileTree } from "../src/files/Tree.tsx";
import { ChangesTool } from "../src/changes/Changes.tsx";
import { Trees } from "../src/trees/Trees.tsx";
import { GitLogTab } from "../src/gitlog/GitLog.tsx";
import { ProjectsTab } from "../src/projects/ProjectsTab.tsx";
import { SessionsTool } from "../src/sessions/Sessions.tsx";
import { mount, settled, until, window } from "./dom.ts";

test("every item a view's menu offers for its row in hand can be found in the command box, beside the row's name", { timeout: 60000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "x\n" });
  host.changes.set(p.id, [{ path: "a.ts", index: " ", worktree: "M", conflict: false }]);
  host.worktrees.push({ path: "/work/orchard-fix", branch: "fix", main: false });
  host.addSession(p.id, "Fix the form", { state: "idle" });
  host.commits = [{ id: "3f9c1a2", parents: ["1"], author: "Claude", email: "", date: "2026-03-01T10:00:00Z", subject: "Return the failing field" }];
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length);
  await settled(() => app.switchProject(p.id));
  await app.refreshStatus();
  const views = await mount(
    h(App.Provider, { value: app }, [
      h(FileTree, {}),
      h(ChangesTool, {}),
      h(Trees, {}),
      h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } }),
      h(ProjectsTab, {}),
      h(SessionsTool, {}),
    ]),
  );
  t.after(() => views.unmount());
  // A row of each kind in hand, by the keyboard.
  const keys = ["a.ts", "/work/orchard-fix", p.id];
  await until(() => keys.every((k) => !!views.root.querySelector(`[data-menu-key="${k}"]`)) && views.root.querySelectorAll(".diff-rows [data-menu-key]").length > 0);
  const rows = [...keys.flatMap((k) => [...views.root.querySelectorAll<HTMLElement>(`[data-menu-key="${k}"]`)]), views.root.querySelector<HTMLElement>(".diff-rows [data-menu-key]")!, views.root.querySelector<HTMLElement>(".session-row")!];
  for (const row of rows) {
    const target = row.matches("button, [tabindex]") ? row : (row.querySelector<HTMLElement>("button, [tabindex]") ?? row);
    await settled(() => target.dispatchEvent(new window.FocusEvent("focusin", { bubbles: true }) as unknown as Event));
  }
  const offered = viewMenuItems(app).filter(({ item }) => !item.disabled);
  const whats = new Set(offered.map((o) => o.what));
  for (const what of ["a.ts", "orchard-fix", "orchard", "Fix the form"]) assert.ok([...whats].some((w) => w.includes(what)), `a menu for ${what} in ${JSON.stringify([...whats])}`);

  app.store.set({ command: { chip: "Actions" } });
  const box = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => box.unmount());
  const type = (text: string) =>
    settled(() => {
      const input = box.root.querySelector<HTMLInputElement>("input[role=combobox]")!;
      input.value = text;
      input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
    });
  for (const { what, item } of offered) {
    await type(item.label);
    const found = [...box.root.querySelectorAll(".command-row")].some((r) => r.textContent!.includes(item.label) && r.textContent!.includes(what));
    assert.ok(found, `${item.label} for ${what}`);
  }
});
