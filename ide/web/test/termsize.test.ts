// Which window sizes a terminal: the one that typed last. The others are told
// the size and fit it, and send none of their own.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { Controller } from "../src/app/controller.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { fitFont, minFontSize } from "../src/term/fit.ts";
import { terminal } from "../src/term/terminals.ts";
import { button, mount, settled, until, window } from "./dom.ts";
import { FitAddon } from "@xterm/addon-fit";
import { h } from "preact";
import { SizedElsewhere } from "../src/term/SizedElsewhere.tsx";

test("a window that did not size a terminal shrinks its text to the columns, down to a size that can be read", () => {
  // 100 columns fit at 14 px; the PTY has 80, 100 and 200.
  assert.equal(fitFont(14, 100, 80), 14, "text never grows past the chosen size");
  assert.equal(fitFont(14, 100, 100), 14);
  assert.equal(fitFont(14, 100, 120), 11.5);
  assert.equal(fitFont(14, 100, 200), minFontSize, "past the smallest, it scrolls sideways");
});

test("the window that types sizes the terminal; the other sends no size and is told it was sized elsewhere", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "working" });
  const resizes: unknown[] = [];
  const window = () => {
    const app = deskController(createClient(host.connect), memoryStorage());
    const call = app.transport.call.bind(app.transport);
    app.transport.call = ((method: string, params: { by?: string }) => {
      if (method === "term.resize") resizes.push(params.by === desk.windowId ? "desk" : "phone");
      return call(method as never, params as never);
    }) as typeof app.transport.call;
    t.after(() => (app.dispose(), app.transport.close()));
    return app;
  };
  const desk = window();
  const phone = window();
  await until(() => desk.state.conn.status === "connected" && phone.state.conn.status === "connected");
  const held = (app: Controller) => {
    const h = terminal(app, s.termId!, "claude");
    let elsewhere = false;
    h.onSizedElsewhere((e) => (elsewhere = e));
    return { h, elsewhere: () => elsewhere };
  };
  const d = held(desk);
  const ph = held(phone);
  let ready = 0;
  d.h.onReady(() => ready++);
  ph.h.onReady(() => ready++);
  await until(() => ready === 2);
  assert.deepEqual(resizes, [], "opening a terminal sends no size");
  d.h.takeSize();
  await until(() => ph.elsewhere());
  assert.ok(!d.elsewhere());
  assert.equal(host.terminals.get(s.termId!)?.sizedBy, desk.windowId);
  // The phone types: it takes the size over, even at the same size.
  ph.h.takeSize();
  await until(() => d.elsewhere() && !ph.elsewhere());
  assert.deepEqual(resizes, ["desk", "phone"]);
  // Typing again from the window that sizes it sends nothing new.
  ph.h.takeSize();
  await until(() => true);
  assert.deepEqual(resizes, ["desk", "phone"]);
});

test("under a terminal another window sized, Fit to this window takes the size without typing; a window that cannot type is only told", async (t) => {
  let took = 0;
  const held = { takeSize: () => void took++ };
  const owner = await mount(h(SizedElsewhere, { held, canType: true }));
  t.after(() => owner.unmount());
  assert.match(owner.root.textContent!, /^Sized by another window, so its lines may wrap early or run past the edge here\./);
  await settled(() => button(owner.root, "Fit to this window").click());
  assert.equal(took, 1);
  const watcher = await mount(h(SizedElsewhere, { held, canType: false }));
  t.after(() => watcher.unmount());
  assert.equal(watcher.root.textContent, "Sized by another window, so its lines may wrap early or run past the edge here.");
  assert.ok(watcher.root.querySelector("button") === null);
});

// Fitting reads the box's computed size, which makes a browser lay the page
// out again after the echo of the key before. The window that sizes the
// terminal follows its box with a ResizeObserver, so a key fits nothing.
test("typing in a terminal fits it when it takes the size, not again on every key", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Typed in", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.conn.status === "connected");
  const held = terminal(app, s.termId!, "claude");
  let ready = false;
  held.onReady(() => (ready = true));
  await until(() => ready);
  for (const side of ["clientWidth", "clientHeight"]) Object.defineProperty(held.element, side, { value: 600 });
  const container = window.document.createElement("div") as unknown as HTMLElement;
  window.document.body.appendChild(container as never);
  const off = held.mount(container);
  t.after(off);
  let fits = 0;
  const propose = FitAddon.prototype.proposeDimensions;
  FitAddon.prototype.proposeDimensions = function (this: FitAddon) {
    fits++;
    return propose.call(this);
  };
  t.after(() => (FitAddon.prototype.proposeDimensions = propose));
  held.term.input("a", true);
  await until(() => host.terminals.get(s.termId!)?.input.length === 1);
  await new Promise((r) => setTimeout(r, 300));
  const before = fits;
  assert.ok(before > 0, "the first key takes the size and fits");
  for (let i = 0; i < 49; i++) held.term.input("a", true);
  await until(() => host.terminals.get(s.termId!)?.input.length === 50);
  assert.equal(fits - before, 0, "the next 49 keys fit nothing");
});
