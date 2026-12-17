// What a keyboard and a screen reader meet on the desk: names, roles, the
// Tab stop of a strip, live regions that are there before their words, and
// the caret that stops blinking when less motion is asked for.
import { mount, settled, window, until, button } from "./dom.ts";
import { mock, test } from "node:test";
import assert from "node:assert/strict";
import { Fragment, h } from "preact";
import { render } from "preact-render-to-string";
import { act } from "preact/test-utils";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { EditorArea } from "../src/app/EditorArea.tsx";
import { Dialogs } from "../src/app/Overlays.tsx";
import { LateDialogs, Notice } from "../src/app/lateOverlays.tsx";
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
import { SettingsTab, searchText } from "../src/settings/Settings.tsx";
import { SessionsTool, foundText } from "../src/sessions/Sessions.tsx";
import { shownText } from "../src/sessions/model.ts";
import { inputName } from "../src/term/Terminal.tsx";
import { editorKeysText } from "../src/editor/CodeEditor.tsx";
import { shortcuts } from "../src/app/HelpDialog.tsx";
import { MergeCard, mergeStateText } from "../src/review/merge/MergeCard.tsx";
import { readWebFile, ruleOf, webFiles } from "./webfiles.ts";
import { Trees } from "../src/trees/Trees.tsx";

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
  const view = await mount(h(App.Provider, { value: app }, [h(Notice, { onOpen: undefined }), h(LateDialogs, {})]));
  t.after(() => view.unmount());
  const live = view.root.querySelector("[aria-live]")!;
  assert.equal(live.textContent, "");
  // The notice's code loads with the first notice.
  act(() => app.store.set({ toast: { title: "Flockdeck", text: "Deleted the file.", action: { label: "Undo", run() {} } } }));
  assert.ok(view.root.querySelector("[aria-live]") === live);
  assert.equal(live.textContent, "Flockdeck. Deleted the file.");
  await until(() => !!view.root.querySelector(".toast"));
  assert.equal(view.root.querySelector(".toast-area")!.hasAttribute("aria-live"), false, "the buttons are not read out");
  mock.timers.enable({ apis: ["setTimeout"] });
  try {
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
  // Its settings outlast the notice, which goes as they open.
  await settled(() => button(view.root, "Notification settings").click());
  assert.equal(app.state.toast, undefined);
  const title = () => {
    const d = view.root.querySelector('[role="dialog"]');
    return d && window.document.getElementById(d.getAttribute("aria-labelledby")!)?.textContent;
  };
  await until(() => title() === "Notifications");
});

test("a dialog whose code loads as it opens takes the focus, and gives it back when it closes", { timeout: 20000 }, async (t) => {
  const app = deskController(createClient(new FakeHost().connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, [h("button", { type: "button" }, "Delete"), h(LateDialogs, {})]));
  t.after(() => view.unmount());
  const opener = button(view.root, "Delete");
  opener.focus();
  act(() => app.store.set({ dialog: { kind: "confirm", title: "Delete a.ts?", text: "", action: "Delete", busy: "Deleting...", danger: true, run: async () => {} } }));
  await until(() => !!view.root.querySelector('[role="dialog"]'));
  assert.ok(active() === button(view.root, "Cancel"), "the focus starts on Cancel");
  await settled(() => button(view.root, "Cancel").click());
  assert.ok(!view.root.querySelector('[role="dialog"]'), "the dialog closed");
  assert.ok(active() === opener, "the focus is back on what opened it");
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
  assert.ok(view.root.querySelector(".group-body > h2.sr") === null);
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
  assert.ok(active() === stripes()[1]);
  await key("ArrowUp");
  await key("ArrowUp");
  assert.ok(active() === stripes().at(-1), "round from the first to the last");
  await key("Home");
  assert.ok(active() === stripes()[0]);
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

const type = (field: HTMLInputElement, text: string) =>
  settled(() => {
    field.value = text;
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });

test("a settings search says how many pages and settings it found, from a region there before it", { timeout: 20000 }, async (t) => {
  assert.equal(searchText("zzzz ", []), 'No settings match "zzzz".');
  assert.equal(searchText("reset", [{ matched: ["Reset layout"] }]), "1 page, 1 setting. Enter opens the first.");
  assert.equal(searchText("general", [{ matched: [] }]), "1 page. Enter opens the first.");
  const app = deskController(createClient(new FakeHost().connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(SettingsTab, {})));
  t.after(() => view.unmount());
  const region = view.root.querySelector('.settings-side [role="status"]')!;
  assert.equal(region.textContent, "");
  await type(view.root.querySelector<HTMLInputElement>('input[aria-label="Search settings"]')!, "reset layout");
  assert.ok(view.root.querySelector('.settings-side [role="status"]') === region, "the same region, there before");
  assert.equal(region.textContent, "1 page, 1 setting. Enter opens the first.");
});

test("filtering the sessions says how many are left, and a conversation search what it found", { timeout: 20000 }, async (t) => {
  assert.equal(shownText(0), "No sessions match.");
  assert.equal(shownText(2), "2 sessions shown.");
  assert.equal(foundText({ result: undefined, error: undefined } as never), "");
  assert.equal(foundText({ result: { matches: [] }, error: undefined } as never), "No conversation says that.");
  assert.equal(foundText({ result: { matches: [{}, {}, {}] }, error: undefined } as never), "3 conversations found.");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  for (const name of ["Fix login", "Docs", "Tests", "Lint", "Release", "Search"]) host.addSession(p.id, name);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => (app.state.sessions?.length ?? 0) >= 6);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  const label = () => [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Filter sessions");
  await until(() => !!label());
  const field = window.document.getElementById(label()!.getAttribute("for")!) as unknown as HTMLInputElement;
  const region = () => view.root.querySelector('.session-filter [role="status"]')!;
  assert.equal(region().textContent, "");
  await type(field!, "fix");
  assert.equal(region().textContent, "1 session shown.");
  await type(field!, "nothing like it");
  assert.equal(region().textContent, "No sessions match.");
});

test("the editor, where Tab indents, tells a screen reader and the shortcuts list how to move on from it", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", { "a.ts": "x\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ layout: { groups: [{ tabs: [{ kind: "file", path: "a.ts", checkout: "" }], active: 0 }], focused: 0, ratios: [1] } });
  const view = await mount(h(App.Provider, { value: app }, h(EditorArea, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".cm-content"));
  const said = view.root.querySelector(".cm-content")!.getAttribute("aria-describedby");
  assert.ok(said, "the editor is described");
  assert.equal(document.getElementById(said)?.textContent, editorKeysText);
  assert.ok(shortcuts({}, false, false).some(([k]) => k === "Escape, then Tab"), "the shortcuts list has it");
  // The keys that stand in for a right click and a tab's close button are listed too.
  assert.ok(shortcuts({}, false, false).some(([k, v]) => k.startsWith("Shift+F10") && /menu/.test(v)));
  assert.ok(shortcuts({}, false, false).some(([k, v]) => k === "Delete" && /Close the focused tab/.test(v) && /bookmark/.test(v)));
});

test("a terminal's input is named by what it is the terminal of", () => {
  assert.equal(inputName("Fix login"), "Fix login, terminal input");
  assert.equal(inputName(undefined), "Terminal input");
});

test("a merge card reads out why it is blocked, or that it would conflict, from a region there before", { timeout: 20000 }, async (t) => {
  assert.equal(mergeStateText(undefined, undefined), "");
  assert.equal(mergeStateText("checks are running", undefined), "Blocked: checks are running");
  assert.equal(mergeStateText("checks are running", "Merging would conflict in 1 file"), "Blocked: checks are running. Merging would conflict in 1 file");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(MergeCard, { checkout: "/work/orchard-wt/side" })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector('.merge-card [role="status"]'));
  const region = view.root.querySelector('.merge-card [role="status"]')!;
  assert.equal(region.textContent, "");
  host.merge = { ...host.merge, blocked: "checks are running" };
  host.emit("vcs.changed", { projectId: p.id, checkout: "/work/orchard-wt/side" });
  await until(() => region.textContent === "Blocked: checks are running");
});

test("the focus ring is white on every selected fill, where blue would not stand out", () => {
  for (const selector of [".tree-row.is-selected:focus-visible", ".change.is-selected:focus-visible", ".command-row.is-selected:focus-visible", ".debug-frames button.on:focus-visible", '.settings-nav button[aria-current="page"]:focus-visible', ".diff-num.is-picked:focus-visible"])
    assert.match(ruleOf("src/styles/base.css", selector), /outline-color: var\(--tx-hi\)/, selector);
});

test("an error a view shows is read out as it appears: it goes through ErrorText, whose role is alert", () => {
  // A field's own error is not: the field names it as its description, read when the field is.
  const own = new Set(["src/controls/Notes.tsx", "src/controls/Field.tsx"]);
  for (const file of webFiles("src", ".tsx").filter((f) => !own.has(f)))
    assert.ok(!/class="[^"]*\bfield-error\b/.test(readWebFile(file)), `${file} draws an error with no role, so a screen reader is not told`);
});

test("every control filled with the focus ring's blue gets the ring in the text colour, so it stands out from the fill", () => {
  const blue = /background(-color)?:\s*var\(--bl\)/;
  for (const file of webFiles("src", ".css")) {
    const css = readWebFile(file).replace(/\/\*[\s\S]*?\*\//g, "");
    for (const m of css.matchAll(/([^{}]+)\{([^}]*)\}/g)) {
      if (!blue.test(m[2]!)) continue;
      // A meter's bar is drawn by a pseudo-element, which takes no focus; a hover state is the control again.
      for (const selector of m[1]!.split(",").map((s) => s.trim()).filter((s) => !s.includes("::") && !s.includes(":hover")))
        assert.match(ruleOf("src/styles/base.css", `${selector}:focus-visible`), /outline-color: var\(--tx-hi\)/, `${file}: ${selector}`);
    }
  }
});

test("a picked diff line and the chosen accent, whose own outline would hide it, still show the focus ring", () => {
  for (const selector of [".diff-pick.is-on:focus-visible", '.swatch[aria-pressed="true"]:focus-visible'])
    assert.match(ruleOf("src/styles/base.css", selector), /outline: var\(--ring\);/, selector);
});

async function treesPage(t: { after: (f: () => unknown) => void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.worktrees.push({ path: "/work/orchard-wt/moves", branch: "moves", merged: true }, { path: "/work/orchard-wt/next", branch: "next", ahead: 1 });
  host.branches.push("moves", "next");
  const app = deskController(createClient(host.connect), memoryStorage());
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

test("a session on screen that waits or finishes gets no notice, but a screen reader is told, a burst in one", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const a = host.addSession(p.id, "api", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  app.helperSettleMs = 0;
  await until(() => !!app.state.sessions?.length);
  await settled(() => app.switchProject(p.id));
  await settled(() => app.openSession(a.id));
  assert.ok(app.visibleSessions().includes(a.id));
  const v = await mount(h(Announcer, {}));
  t.after(() => v.unmount());
  const heard = () => v.root.textContent ?? "";
  host.setSession(a.id, { state: "waiting", waitingFor: "permission" });
  await until(() => /api is waiting/.test(heard()), 3000);
  assert.equal(app.state.toast, undefined, "no notice over what is on screen");
  // Back to work and waiting again within moments: told once more, not joined with itself.
  host.setSession(a.id, { state: "working" });
  await settled();
  host.setSession(a.id, { state: "waiting", waitingFor: "permission" });
  await until(() => /api is waiting/.test(heard()), 3000);
  assert.doesNotMatch(heard(), /sessions are waiting/);
  // Two on screen that finish together are told in one.
  const b = host.addSession(p.id, "web", { state: "working", parentId: a.id });
  const c = host.addSession(p.id, "docs", { state: "working", parentId: a.id });
  host.setSession(b.id, {});
  host.setSession(c.id, {});
  await until(() => app.state.sessions?.length === 3);
  await settled(() => app.openSession(b.id));
  await settled(() => app.openSession(c.id));
  await settled(() => app.splitFocused());
  assert.deepEqual([b.id, c.id].filter((x) => app.visibleSessions().includes(x)), [b.id, c.id]);
  host.setSession(b.id, { state: "idle" });
  host.setSession(c.id, { state: "idle" });
  await until(() => /2 sessions have finished: web and docs/.test(heard()), 3000);
});
