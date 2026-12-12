// What a keyboard and a screen reader meet on the desk: names, roles, the
// Tab stop of a strip, live regions that are there before their words, and
// the caret that stops blinking when less motion is asked for.
import { after, mock, test } from "node:test";
import assert from "node:assert/strict";
import { Fragment, h } from "preact";
import { render } from "preact-render-to-string";
import { act } from "preact/test-utils";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { EditorArea } from "../src/app/EditorArea.tsx";
import { Toast } from "../src/app/Overlays.tsx";
import { Splitter, useMenu } from "../src/app/bits.tsx";
import { Stripe } from "../src/app/ToolWindow.tsx";
import { announce, Announcer } from "../src/app/announce.tsx";
import { TestsSaid } from "../src/testing/said.tsx";
import { cycleRegion } from "../src/app/dockfocus.ts";
import { caretBlinkRate } from "../src/app/motion.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { Status, Tab, TreeRow } from "../src/controls/index.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Over } from "../src/pair/RemoteRoot.tsx";
import { announcedText } from "../src/testing/tests.ts";
import { mount, settled, window } from "./dom.ts";

after(() => window.happyDOM.close());

const active = (): Element | null => window.document.activeElement as unknown as Element | null;

test("a tab strip is one Tab stop, its selected tab, and a tab says it is unsaved or in conflict", () => {
  const on = render(h(Tab, { title: "main.go", selected: true, unsaved: true, conflict: true }));
  const off = render(h(Tab, { title: "util.go", selected: false }));
  assert.match(on, /role="tab"[^>]*tabindex="0"/);
  assert.match(off, /role="tab"[^>]*tabindex="-1"/);
  // The dot is drawn and not read; the words are read and not drawn.
  assert.match(on, /<span aria-hidden="true"> •<\/span><span class="sr">, unsaved<\/span>/);
  assert.match(on, /<span class="sr">, conflict<\/span>/);
  assert.doesNotMatch(off, /unsaved|conflict/);
});

test("a tree row says whether it is selected, as a treeitem does", () => {
  assert.match(render(h(TreeRow, { depth: 0, selected: true, children: "a" })), /aria-selected="true"/);
  assert.match(render(h(TreeRow, { depth: 0, selected: false, children: "a" })), /aria-selected="false"/);
});

test("a status region is on the page before its words, out of the layout while empty", () => {
  const empty = render(h(Status, { text: undefined, class: "menu-note" }));
  assert.equal(empty, '<p role="status" class="sr"></p>');
  assert.equal(render(h(Status, { as: "div", text: "Sent.", class: "menu-note" })), '<div role="status" class="menu-note">Sent.</div>');
});

test("a run of tests is read out as it starts and when it ends, not at each result", () => {
  const counts = { passed: 3, failed: 1, skipped: 0, running: 2 };
  assert.equal(announcedText(undefined), "");
  assert.equal(announcedText({ state: "running", counts } as never), "Tests running");
  assert.equal(announcedText({ state: "passed", counts: { ...counts, running: 0 } } as never), "3 passed, 1 failed");
});

test("the editor's caret stops blinking when the system asks for less motion", () => {
  const g = globalThis as { matchMedia?: unknown };
  const was = g.matchMedia;
  try {
    g.matchMedia = (q: string) => ({ matches: q === "(prefers-reduced-motion: reduce)" });
    assert.equal(caretBlinkRate(), 0);
    g.matchMedia = () => ({ matches: false });
    assert.equal(caretBlinkRate(), 1200);
  } finally {
    g.matchMedia = was;
  }
});

test("Enter on a splitter puts it back, as a double click does", async (t) => {
  let reset = 0;
  const view = await mount(h(Splitter, { axis: "x", label: "Width", now: 50, min: 0, max: 100, onDrag() {}, onReset: () => reset++ }));
  t.after(() => view.unmount());
  const sep = view.root.querySelector<HTMLElement>("[role=separator]")!;
  await act(() => void sep.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true })));
  assert.equal(reset, 1);
});

test("a button that opens a menu says whether the menu is open", async (t) => {
  function Opener() {
    const menu = useMenu();
    return h("div", null, h("button", { type: "button", "aria-haspopup": "menu", "aria-expanded": menu.isOpen, onClick: (e: Event) => menu.open(e, [{ label: "One", run() {} }]) }, "Options"), menu.node);
  }
  const view = await mount(h(Opener, {}));
  t.after(() => view.unmount());
  const b = view.root.querySelector("button")!;
  assert.equal(b.getAttribute("aria-expanded"), "false");
  await settled(() => b.click());
  assert.equal(b.getAttribute("aria-expanded"), "true");
});

test("a notice is read from a region that is there before it, an action keeps it up, and F6 reaches it", { timeout: 20000 }, async (t) => {
  const app = deskController(createClient(new FakeHost().connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Toast, { onOpen: undefined })));
  t.after(() => view.unmount());
  const live = view.root.querySelector(".toast-area > [aria-live]")!;
  assert.equal(live.textContent, "");
  assert.equal(view.root.querySelector(".toast-area")!.hasAttribute("aria-live"), false, "the buttons are not read out");
  mock.timers.enable({ apis: ["setTimeout"] });
  try {
    act(() => app.store.set({ toast: { title: "Flockdeck", text: "Deleted the file.", action: { label: "Undo", run() {} } } }));
    assert.equal(view.root.querySelector(".toast-area > [aria-live]"), live);
    assert.equal(live.textContent, "Flockdeck. Deleted the file.");
    mock.timers.tick(60000);
    assert.ok(app.state.toast, "a notice with an action waits to be dismissed");
    act(() => app.store.set({ toast: { title: "Flockdeck", text: "Fixes is waiting for you.", sessionId: "s1", waiting: true } }));
    mock.timers.tick(60000);
    assert.ok(app.state.toast?.waiting, "a session waiting for you stays up until it is dealt with");
    act(() => app.store.set({ toast: { title: "Fixes finished", text: "Its branch is ready to review.", sessionId: "s1", review: true } }));
    mock.timers.tick(60000);
    assert.ok(app.state.toast?.review, "a notice with Open and Review stays until it is dismissed");
  } finally {
    mock.timers.reset();
  }
  await settled();
  cycleRegion(1);
  assert.ok(active()?.closest(".toast"), "F6 goes to the notice");
});

test("a tab whose view has no heading is headed by its title, for a screen reader", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", { "a.ts": "x\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ layout: { groups: [{ tabs: [{ kind: "diff", path: "a.ts", checkout: "" }, { kind: "log" }], active: 0 }], focused: 0, ratios: [1] } });
  const view = await mount(h(App.Provider, { value: app }, h(EditorArea, {})));
  t.after(() => view.unmount());
  await settled();
  assert.equal(view.root.querySelector(".group-body > h2.sr")?.textContent, "a.ts diff");
  assert.equal(view.root.querySelector("[role=tablist]")?.getAttribute("aria-label"), "Open tabs");
  // The body is the selected tab's panel, named by that tab.
  const panel = view.root.querySelector(".group-body")!;
  const selected = view.root.querySelector("[role=tab][aria-selected=true]")!;
  assert.equal(panel.getAttribute("role"), "tabpanel");
  assert.equal(panel.getAttribute("aria-labelledby"), selected.id);
  assert.equal(selected.getAttribute("aria-controls"), panel.id);
  // A view with its own heading gets no second one.
  await settled(() => app.store.set({ layout: { ...app.state.layout, groups: [{ ...app.state.layout.groups[0]!, active: 1 }] } }));
  assert.equal(view.root.querySelector(".group-body > h2.sr"), null);
});

test("a screen over the live window is a modal alert: what is under it is inert, and the focus starts on its first button", async (t) => {
  const view = await mount([h("div", { class: "under" }, h("button", { type: "button" }, "Under")), h(Over, { label: "This is not the machine you paired with", children: h("button", { type: "button" }, "Forget this machine") })]);
  t.after(() => view.unmount());
  await settled();
  const over = view.root.querySelector(".remote-over")!;
  assert.equal(over.getAttribute("role"), "alertdialog");
  assert.equal(over.getAttribute("aria-modal"), "true");
  assert.ok(view.root.querySelector(".under")!.hasAttribute("inert"));
  assert.equal(active()?.textContent, "Forget this machine");
});

test("the tool window bar is one Tab stop, and the arrow keys move between its buttons", { timeout: 20000 }, async (t) => {
  const app = deskController(createClient(new FakeHost().connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Stripe, { side: "left" })));
  t.after(() => view.unmount());
  await settled();
  const stripes = () => [...view.root.querySelectorAll<HTMLElement>(".stripe")];
  assert.equal(stripes().filter((b) => b.getAttribute("tabindex") === "0").length, 1, "one Tab stop");
  const bar = view.root.querySelector(".stripe-bar")!;
  stripes()[0]!.focus();
  const key = (k: string) => act(() => void active()!.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true })));
  await key("ArrowDown");
  assert.equal(active(), stripes()[1]);
  await key("ArrowUp");
  await key("ArrowUp");
  assert.equal(active(), stripes().at(-1), "round from the first to the last");
  await key("Home");
  assert.equal(active(), stripes()[0]);
  assert.ok(bar.contains(active()));
});

test("a run that ends and a test run's start and end are read, from regions there before them", { timeout: 20000 }, async (t) => {
  const app = deskController(createClient(new FakeHost().connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Fragment, null, h(Announcer, {}), h(TestsSaid, {}))));
  t.after(() => view.unmount());
  const regions = () => [...view.root.querySelectorAll("[role=status]")].map((r) => r.textContent);
  assert.deepEqual(regions(), ["", ""]);
  announce("npm test has ended");
  await new Promise((r) => setTimeout(r, 150));
  await settled();
  assert.deepEqual(regions(), ["npm test has ended", ""]);
  const counts = { passed: 2, failed: 0, skipped: 0, running: 1 };
  await settled(() => app.desk.tests.store.set({ summary: { state: "running", counts } as never }));
  assert.equal(regions()[1], "Tests running");
  await settled(() => app.desk.tests.store.set({ summary: { state: "passed", counts: { ...counts, passed: 3, running: 0 } } as never }));
  assert.equal(regions()[1], "3 passed");
});
