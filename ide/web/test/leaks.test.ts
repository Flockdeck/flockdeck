// Opening and closing each tool window and dock view many times leaves no
// listener, subscription or timer behind: each one held would keep its view's
// state alive and run on every event after.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { DockView, Tool } from "../src/app/controller.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { Shell } from "../src/app/Shell.tsx";
import { tabId, type Tab } from "../src/app/layout.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { mount, settled } from "./dom.ts";
import { holdings } from "./holdings.ts";

test("opening and closing each tool window, dock view and kind of tab 10 more times holds no more listeners than a few times", { timeout: 120000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "// TODO one\n", "b/c.ts": "x\n" });
  const s = host.addSession(p.id, "Fixes", { state: "idle" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  app.openFile("a.ts");
  await settled();
  const now = holdings(app);
  const tools: Tool[] = ["files", "sessions", "needs", "changes", "team", "review", "structure"];
  const docks: DockView[] = ["usages", "hierarchy", "problems", "todo", "bookmarks", "debug", "tests", "terminal"];
  const tabs: Tab[] = [
    { kind: "file", path: "b/c.ts", checkout: "" },
    { kind: "session", sessionId: s.id },
    { kind: "gitLog", checkout: "" },
    { kind: "history", path: "a.ts", checkout: "" },
    { kind: "settings" },
  ];
  const cycle = async (open: () => void, close: () => void) => {
    await settled(open);
    await settled(close);
  };
  const views = [
    ...tools.map((tool) => ({ name: `the ${tool} tool`, open: () => app.showTool(tool, false), close: () => app.hidePane(tool) })),
    ...docks.map((dock) => ({ name: `the ${dock} dock`, open: () => app.showDock(dock), close: () => app.hidePane(dock === "debug" || dock === "tests" || dock === "terminal" ? dock : "results") })),
    ...tabs.map((tab) => ({ name: `a ${tab.kind} tab`, open: () => app.open(tab), close: () => app.close(tabId(tab)) })),
  ];
  for (const v of views) {
    // A few times first, for what is made once and kept, such as a lazy
    // view's code and what it starts when it arrives.
    for (let i = 0; i < 3; i++) await cycle(v.open, v.close);
    await new Promise((r) => setTimeout(r, 200));
    await settled();
    const once = now();
    // Ten more: a view that leaks once per opening, or every other one, holds
    // more after them.
    for (let i = 0; i < 10; i++) await cycle(v.open, v.close);
    await new Promise((r) => setTimeout(r, 50));
    await settled();
    const many = now();
    for (const [kind, n] of many) assert.ok(n <= (once.get(kind) ?? 0), `${v.name}: ${kind} held ${once.get(kind) ?? 0} after 3 openings, ${n} after 13`);
  }
});
