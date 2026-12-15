// The desk with a keyboard and no mouse: what a key closes or puts away
// leaves the focus somewhere near, not on the page, where Tab starts over.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { EditorArea } from "../src/app/EditorArea.tsx";
import { Shell } from "../src/app/Shell.tsx";
import type { Tab } from "../src/app/layout.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { deskController } from "./deskapp.ts";
import { button, mount, settled, until, window } from "./dom.ts";

const key = (el: Element, k: string) => el.dispatchEvent(new window.KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true }) as unknown as Event);

test("Delete on a tab closes it and leaves the focus on the tab shown next", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const tabs: Tab[] = [{ kind: "settings" }, { kind: "log" }, { kind: "signinHelp" }];
  app.store.set({ layout: { groups: [{ tabs, active: 1 }], focused: 0, ratios: [1] } });
  const view = await mount(h(App.Provider, { value: app }, h(EditorArea, {})));
  t.after(() => view.unmount());
  const selected = () => view.root.querySelector<HTMLElement>('[role="tab"][aria-selected="true"]')!;
  await until(() => !!selected());
  selected().focus();
  await settled(() => key(selected(), "Delete"));
  await settled();
  assert.equal(view.root.querySelectorAll('[role="tab"]').length, 2);
  assert.ok(document.activeElement === selected(), `focus on ${document.activeElement?.tagName} ${document.activeElement?.className}`);
});

test("Dismiss on a notice leaves the focus on a control near it, not on the page", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  host.version = "1.0.14";
  host.releaseNotes = "## 1.0.14\n\n- Faster.\n";
  const storage = memoryStorage();
  storage.setItem("flockdeck.whatsNew", "1.0.13");
  const app = deskController(createClient(host.connect), storage);
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".whatsnew-notice"));
  const dismiss = button(view.root.querySelector(".whatsnew-notice")!, "Dismiss");
  dismiss.focus();
  await settled(() => dismiss.click());
  await until(() => !view.root.querySelector(".whatsnew-notice"));
  await until(() => document.activeElement !== document.body).catch(() => assert.fail("the focus stayed on the page"));
  const at = document.activeElement;
  assert.ok(at instanceof window.HTMLElement && view.root.contains(at as unknown as Node), `focus on ${at?.tagName}`);
});
