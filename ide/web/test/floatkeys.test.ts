// A floating pane moved and sized from the keyboard, as its head and corner
// do under the pointer.
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Floats, PaneLayer } from "../src/dock/Panes.tsx";
import { floatSaid, keyedRect } from "../src/dock/floatKeys.ts";
import { settled, mount, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const win = { w: 1000, h: 800 };
const r = { x: 100, y: 100, w: 400, h: 300 };

test("an arrow moves a floating pane 10 px, 50 with Shift, and keeps it in the window", () => {
  assert.deepEqual(keyedRect(r, "ArrowRight", false, "move", win), { ...r, x: 110 });
  assert.deepEqual(keyedRect(r, "ArrowUp", true, "move", win), { ...r, y: 50 });
  assert.deepEqual(keyedRect({ ...r, x: 5 }, "ArrowLeft", true, "move", win), { ...r, x: 0 });
  // Enough of it stays in the window to be found again.
  assert.deepEqual(keyedRect({ ...r, x: 955 }, "ArrowRight", true, "move", win), { ...r, x: 960 });
  assert.equal(keyedRect(r, "a", false, "move", win), undefined);
});

test("an arrow sizes a floating pane from its corner, no smaller than its corner allows and within the window", () => {
  assert.deepEqual(keyedRect(r, "ArrowDown", false, "size", win), { ...r, h: 310 });
  assert.deepEqual(keyedRect({ ...r, w: 250 }, "ArrowLeft", true, "size", win), { ...r, w: 240 });
  assert.deepEqual(keyedRect({ ...r, w: 880 }, "ArrowRight", true, "size", win), { ...r, w: 900 });
});

test("the place or size is said, with the keys when the mode starts", () => {
  assert.equal(floatSaid("Files", r, "move", false), "100 from the left, 100 from the top");
  assert.equal(floatSaid("Files", r, "size", false), "400 by 300 pixels");
  assert.match(floatSaid("Files", r, "move", true), /^Moving Files: 100 from the left, 100 from the top\. .*Shift.*Enter keeps it, Esc puts it back\.$/);
});

async function floating(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "a\n" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  await settled(() => app.switchProject(p.id));
  await settled(() => app.movePane("files", { at: "float" }));
  app.setPaneFloat("files", { x: 100, y: 100, w: 400, h: 300 });
  const view = await mount(h(App.Provider, { value: app }, [h(Floats, {}), h(PaneLayer, {})]));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector('[aria-label="Options for Files"]'));
  const choose = async (label: string) => {
    await settled(() => view.root.querySelector<HTMLButtonElement>('[aria-label="Options for Files"]')!.click());
    const item = [...view.root.querySelectorAll<HTMLButtonElement>("[role=menuitem]")].find((m) => m.textContent?.trim() === label)!;
    assert.ok(item, `the menu has ${label}`);
    await settled(() => item.click());
  };
  const press = (key: string, shiftKey = false) => settled(() => void document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key, shiftKey, bubbles: true })));
  const float = () => view.root.querySelector<HTMLElement>(".pane-float")!;
  const said = () => float().querySelector("[role=status]")!.textContent;
  return { app, view, choose, press, float, said };
}

test("Move in a floating pane's menu moves it with the arrows, says where it is, and Enter keeps it", { timeout: 20000 }, async (t) => {
  const { app, choose, press, float, said } = await floating(t);
  await choose("Move");
  await until(() => document.activeElement === (float() as unknown));
  assert.match(said()!, /^Moving Files/);
  await press("ArrowRight", true);
  await press("ArrowDown");
  assert.equal(float().style.left, "150px");
  assert.equal(said(), "150 from the left, 110 from the top");
  assert.deepEqual(app.state.panes.float.files, { x: 100, y: 100, w: 400, h: 300 }, "saved only on Enter");
  await press("Enter");
  assert.deepEqual(app.state.panes.float.files, { x: 150, y: 110, w: 400, h: 300 });
  assert.equal(said(), "Files moved.");
  // The focus goes back to the pane's Options button.
  await until(() => !!document.activeElement?.matches('[aria-label="Options for Files"]'));
});

test("Resize sizes a floating pane with the arrows, and Esc puts it back", { timeout: 20000 }, async (t) => {
  const { app, choose, press, float, said } = await floating(t);
  await choose("Resize");
  await press("ArrowRight");
  assert.equal(float().style.width, "410px");
  await press("Escape");
  assert.equal(float().style.width, "400px");
  assert.deepEqual(app.state.panes.float.files, { x: 100, y: 100, w: 400, h: 300 });
  assert.equal(said(), "Files put back.");
});
