// The desk with a keyboard and no mouse: what a key closes or puts away
// leaves the focus somewhere near, not on the page, where Tab starts over.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { EditorArea } from "../src/app/EditorArea.tsx";
import type { Tab } from "../src/app/layout.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { deskController } from "./deskapp.ts";
import { mount, settled, until, window } from "./dom.ts";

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
