// The desk: links in a terminal, Go to line and its key in the installed app,
// Esc back to the editor, F6 through the regions, tabs of files with the same
// name, the toolbar's pickers, recent notices, a session's state, Interrupt
// and Settings search.
import { mount, settled, until, window } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { render } from "preact-render-to-string";
import type { ILink, ILinkProvider, Terminal } from "@xterm/xterm";
import type { Session } from "../../proto/ts/proto.ts";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { opens, urlsIn, watchFileLinks, watchLinks, pathsIn } from "../src/term/links.ts";
import { CommandBox } from "../src/search/CommandBox.tsx";
import { StatusBar } from "../src/app/StatusBar.tsx";
import { fileTabNames, reopenItem } from "../src/app/TabStrip.tsx";
import { Chip } from "../src/controls/index.ts";
import { SessionTab } from "../src/sessions/SessionTab.tsx";
import { findSettings, SettingsTab, shownMatches } from "../src/settings/Settings.tsx";
import { actionFor, type Key } from "../src/app/shortcuts.ts";
import { Shell } from "../src/app/Shell.tsx";
import { addNotice } from "../src/notify/recent.ts";
import { fileOpener, findFile } from "../src/term/files.ts";
import { NotificationsDialog } from "../src/notify/Notifications.tsx";

const mouse = { mac: false, touch: false };

async function desk(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "one\ntwo\nthree\n", "src/b.ts": "b\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  await settled(() => app.switchProject(p.id));
  return { host, p, app };
}

test("a terminal finds the web addresses in a line, without the punctuation around them", () => {
  const line = "see https://example.com/a?b=1, and (https://example.com/wiki/X_(y)). Also http://h:8080/.";
  assert.deepEqual(
    urlsIn(line).map((f) => f.url),
    ["https://example.com/a?b=1", "https://example.com/wiki/X_(y)", "http://h:8080/"],
  );
  const [first] = urlsIn(line);
  assert.equal(line.slice(first!.start, first!.end), first!.url);
  assert.deepEqual(urlsIn("no address, ftp://x.y or file:///etc"), []);
});

test("a link in a terminal opens with Ctrl+click, Cmd+click on a Mac, and only a web address", () => {
  let provider: ILinkProvider | undefined;
  const term = {
    cols: 80,
    registerLinkProvider: (p: ILinkProvider) => ((provider = p), { dispose() {} }),
    buffer: { active: { getLine: (y: number) => (y === 0 ? { translateToString: () => "go to https://example.com now" } : undefined) } },
  } as unknown as Terminal;
  const opened: string[] = [];
  const { handler } = watchLinks(term, mouse, (u) => void opened.push(u));
  let links: ILink[] | undefined;
  provider!.provideLinks(1, (l) => (links = l));
  assert.deepEqual(links![0]!.range, { start: { x: 7, y: 1 }, end: { x: 25, y: 1 } });
  const click = (ctrlKey: boolean, metaKey = false) => ({ ctrlKey, metaKey }) as MouseEvent;
  links![0]!.activate(click(false), links![0]!.text);
  assert.deepEqual(opened, [], "a plain click selects, as in a terminal");
  links![0]!.activate(click(true), links![0]!.text);
  assert.deepEqual(opened, ["https://example.com"]);
  // A link the program marks, as with OSC 8.
  handler.activate(click(true), "javascript:alert(1)", links![0]!.range);
  handler.activate(click(true), "https://flockdeck.example/docs", links![0]!.range);
  assert.deepEqual(opened, ["https://example.com", "https://flockdeck.example/docs"]);
  assert.ok(opens(click(false, true), { mac: true, touch: false }) && !opens(click(true), { mac: true, touch: false }), "Cmd on a Mac, where Ctrl+click is a right click");
});

// A session prints long addresses, as for signing in to Claude or a pull
// request, which the terminal wraps over rows; each opens whole from any of them.
test("a web address the terminal wrapped over rows is one link on each of its rows", () => {
  const rows = ["sign in at https://exa", "mple.com/oauth?code=12", "3 then come back"];
  let provider: ILinkProvider | undefined;
  const term = {
    cols: 22,
    registerLinkProvider: (p: ILinkProvider) => ((provider = p), { dispose() {} }),
    buffer: {
      active: {
        getLine: (y: number) => (y < rows.length ? { isWrapped: y > 0, translateToString: (trim?: boolean) => (trim ? rows[y]!.trimEnd() : rows[y]!.padEnd(22)) } : undefined),
      },
    },
  } as unknown as Terminal;
  watchLinks(term, mouse, () => {});
  const range = { start: { x: 12, y: 1 }, end: { x: 1, y: 3 } };
  for (const y of [1, 2, 3]) {
    let links: ILink[] | undefined;
    provider!.provideLinks(y, (l) => (links = l));
    assert.equal(links?.[0]?.text, "https://example.com/oauth?code=123", `row ${y}`);
    assert.deepEqual(links[0]!.range, range);
  }
});

test("a file path the terminal wrapped over rows opens whole from either row", async () => {
  const rows = ["error in src/component", "s/Panel.tsx:12 here"];
  let provider: ILinkProvider | undefined;
  const term = {
    cols: 22,
    registerLinkProvider: (p: ILinkProvider) => ((provider = p), { dispose() {} }),
    buffer: { active: { getLine: (y: number) => (y < rows.length ? { isWrapped: y > 0, translateToString: () => rows[y]! } : undefined) } },
  } as unknown as Terminal;
  const asked: string[] = [];
  watchFileLinks(term, mouse, async (f) => (asked.push(`${f.path}:${f.line}`), () => {}));
  for (const y of [1, 2]) {
    const links = await new Promise<ILink[] | undefined>((done) => provider!.provideLinks(y, done));
    assert.equal(links?.[0]?.text, "src/components/Panel.tsx:12", `row ${y}`);
    assert.deepEqual(links[0]!.range, { start: { x: 10, y: 1 }, end: { x: 14, y: 2 } });
  }
  assert.deepEqual(asked, ["src/components/Panel.tsx:12", "src/components/Panel.tsx:12"]);
});

test("Go to line, from Search or the caret in the status bar, opens Search ready for a line number", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  await settled(() => app.openFile("a.ts"));
  app.store.set({ cursor: { line: 2, col: 1 }, width: "medium" });
  const bar = await mount(h(App.Provider, { value: app }, h(StatusBar, {})));
  t.after(() => bar.unmount());
  const caret = [...bar.root.querySelectorAll("button")].find((b) => b.textContent === "Ln 2, Col 1");
  assert.ok(caret, "a 1280 px window shows where the caret is");
  await settled(() => caret.click());
  assert.equal(app.state.command?.query, ":");
  await settled(() => app.store.set({ cursor: { line: 2, col: 1, selected: { chars: 12, lines: 2, carets: 1 } } }));
  assert.ok([...bar.root.querySelectorAll("button")].some((b) => b.textContent === "Ln 2, Col 1 (12 chars, 2 lines)"), "a selection's size shows beside the caret");

  // From an action, Search opens again with the line query in place of what was typed.
  app.store.set({ command: { chip: "Actions" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  const input = view.root.querySelector<HTMLInputElement>("input[role=combobox]")!;
  await settled(() => {
    input.value = "go to line";
    input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  const row = [...view.root.querySelectorAll<HTMLButtonElement>(".command-row")].find((r) => r.textContent?.endsWith("Go to line"))!;
  await settled(() => row.click());
  assert.equal(input.value, ":");
  assert.match(view.root.textContent ?? "", /Type a line number, then press Enter\./);
  await settled(() => {
    input.value = ":3";
    input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await settled(() => input.dispatchEvent(new window.KeyboardEvent("keydown", { key: "Enter", bubbles: true }) as unknown as Event));
  const tab = app.activeTab();
  assert.ok(tab?.kind === "file" && tab.line === 3);
});

test("file tabs of the same name show their folders, and every file tab its path on hover", () => {
  const a = { kind: "file", path: "api/index.ts", checkout: "" } as const;
  const b = { kind: "file", path: "index.ts", checkout: "" } as const;
  const c = { kind: "file", path: "web/app.ts", checkout: "" } as const;
  assert.deepEqual(fileTabNames(a, [a, b, c]), { hint: "api", tooltip: "api/index.ts" });
  assert.deepEqual(fileTabNames(b, [a, b, c]), { hint: "top folder", tooltip: "index.ts" });
  assert.deepEqual(fileTabNames(c, [a, b, c]), { hint: undefined, tooltip: "web/app.ts" });
  assert.deepEqual(fileTabNames({ kind: "trees" }, [a]), {});
});

test("a working session is heard as working, not at each tool it runs, and heard again when it waits", async (t) => {
  const { heardState, stateLine } = await import("../src/sessions/model.ts");
  const s = (extra: Partial<Session>) => ({ id: "a", name: "Moves", state: "working", background: 0, stateSince: "2026-12-15T10:00:00Z", ...extra }) as Session;
  assert.equal(stateLine(s({ tool: "Bash" })), "working: Bash");
  assert.equal(heardState(s({ tool: "Bash" })), "working");
  assert.equal(heardState(s({ tool: "Edit", background: 2 })), "working");
  assert.equal(heardState(s({ state: "waiting", waitingFor: "permission", tool: "Bash" })), "waiting: Bash");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const m = host.addSession(p.id, "Moves", { state: "working", tool: "Bash" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.sessions !== undefined);
  const html = render(h(App.Provider, { value: app }, h(SessionTab, { sessionId: m.id })));
  // The state is on the line; the live region stays empty until it changes, so it is not read twice.
  assert.match(html, /<p role="status" class="sr"><\/p>/);
  assert.match(html, /class="session-state muted">working: Bash</);
  assert.equal(html.match(/>working/g)?.length, 1);
});

test("a session tab says its state once, on the line, and a change in the live region", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const m = host.addSession(p.id, "Moves", { state: "idle" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.sessions !== undefined);
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: m.id })));
  t.after(() => view.unmount());
  await settled();
  const region = () => view.root.querySelector(".session-head [role=status]")!.textContent;
  assert.equal(region(), "");
  host.setSession(m.id, { state: "waiting", waitingFor: "question" });
  await until(() => region() !== "");
  assert.match(region()!, /^waiting/);
});

test("the toolbar's project and branch pickers say what they are and that they open a menu", () => {
  const html = render(h(Chip, { label: "Project orchard", menu: true, children: "orchard ▾" }));
  assert.match(html, /aria-label="Project orchard"/);
  assert.match(html, /aria-haspopup="menu"/);
});

test("a session's state is said as it changes, and an ended session offers Resume once", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "exited" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await until(() => app.state.sessions !== undefined);
  const html = render(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  assert.match(html, /<p role="status" class="sr"><\/p>/);
  assert.equal(html.match(/>Resume</g)?.length, 1);
  app.dispose();
});

test("Settings search narrows the pages to those with a matching setting, and Enter opens the first", { timeout: 20000 }, async (t) => {
  assert.deepEqual(findSettings("scrollback").map((f) => f.id), ["terminal"]);
  assert.deepEqual(findSettings("scrollback")[0]!.matched, ["Scrollback"]);
  assert.equal(findSettings("").length, findSettings("  ").length);
  assert.deepEqual(findSettings("zzzz"), []);
  // The settings added in this release, each found on its page.
  assert.deepEqual(findSettings("when you sign in"), [{ id: "general", matched: ["Start Flockdeck when you sign in"] }]);
  assert.deepEqual(findSettings("pairing by email"), [{ id: "devices", matched: ["Allow pairing by email"] }]);
  assert.deepEqual(findSettings("quit"), [{ id: "updates", matched: ["Quit Flockdeck"] }]);
  // A setting is found by what it does, not only by its label.
  assert.deepEqual(findSettings("blink"), [{ id: "terminal", matched: ["Cursor"] }]);
  assert.deepEqual(findSettings("parameter names"), [{ id: "editor", matched: ["Inlay hints"] }]);
  assert.deepEqual(findSettings("lost phone"), [{ id: "devices", matched: ["Revoke"] }]);
  assert.deepEqual(findSettings("release notes"), [{ id: "help", matched: ["What's new"] }]);
  // What someone new types for what they are after: Claude's sign-in before
  // starting at sign-in, the model new sessions use, and the sound of a notice.
  assert.deepEqual(findSettings("log in"), [{ id: "claude", matched: ["Sign-in"] }]);
  assert.ok(findSettings("login").some((f) => f.id === "claude"));
  assert.deepEqual(findSettings("start at login"), [{ id: "general", matched: ["Start Flockdeck when you sign in"] }]);
  assert.deepEqual(findSettings("default model"), [{ id: "project", matched: ["Model for new sessions"] }]);
  assert.deepEqual(findSettings("default provider"), [{ id: "project", matched: ["Provider for new sessions"] }]);
  assert.deepEqual(findSettings("sound"), [{ id: "notifications", matched: ["System notification"] }]);
  // A tool's own name, and a word written as one.
  assert.deepEqual(findSettings("logout"), [{ id: "claude", matched: ["Sign-in"] }]);
  for (const tool of ["prettier", "gofmt"]) assert.deepEqual(findSettings(tool), [{ id: "project", matched: ["Reformat files with the language server when they are saved"] }], tool);
  assert.deepEqual(findSettings("LSP").map((f) => f.id), ["editor", "project"]);
  // And the other words people use for settings that are there.
  assert.deepEqual(findSettings("log out"), [{ id: "claude", matched: ["Sign-in"] }]);
  assert.deepEqual(findSettings("token"), [{ id: "claude", matched: ["API keys"] }]);
  assert.deepEqual(findSettings("disk space"), [{ id: "general", matched: ["Space for versions"] }]);
  assert.deepEqual(findSettings("subagents"), [{ id: "project", matched: ["Ask before a session starts a helper"] }]);
  assert.deepEqual(findSettings("read only"), [{ id: "devices", matched: ["Make Watch"] }]);
  assert.deepEqual(findSettings("permissions"), [{ id: "devices", matched: ["Make Owner"] }]);
  assert.deepEqual(findSettings("security"), [{ id: "audit", matched: ["Audit log"] }]);

  const { app } = await desk(t);
  const view = await mount(h(App.Provider, { value: app }, h(SettingsTab, {})));
  t.after(() => view.unmount());
  const field = view.root.querySelector<HTMLInputElement>('input[aria-label="Search settings"]')!;
  await settled(() => {
    field.value = "reset layout";
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  const nav = [...view.root.querySelectorAll(".settings-nav button")].map((b) => b.textContent);
  assert.deepEqual(nav, ["General", "Reset layout"]);
  await settled(() => {
    field.value = "zzzz";
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  assert.match(view.root.querySelector(".settings-nav")!.textContent!, /No settings match "zzzz"\./);
});

test("Settings search finds a keyboard shortcut by its action, each setting found is its own link, and a long list is counted", { timeout: 20000 }, async (t) => {
  assert.deepEqual(findSettings("go to symbol"), [{ id: "keys", matched: ["Go to symbol"] }]);
  const { app } = await desk(t);
  const view = await mount(h(App.Provider, { value: app }, h(SettingsTab, {})));
  t.after(() => view.unmount());
  const field = view.root.querySelector<HTMLInputElement>('input[aria-label="Search settings"]')!;
  const search = (q: string) =>
    settled(() => {
      field.value = q;
      field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
    });
  await search("go to symbol");
  assert.deepEqual([...view.root.querySelectorAll(".settings-nav button")].map((b) => b.textContent), ["Keys", "Go to symbol"]);
  await settled(() => view.root.querySelector<HTMLElement>(".settings-nav .settings-matched")!.click());
  await until(() => !!view.root.querySelector(".settings-body .is-found"));
  const row = view.root.querySelector(".settings-body .is-found")!;
  assert.match(row.textContent!, /^Go to symbol/);
  assert.ok(document.activeElement === row.querySelector("button"), "its Change button has the focus");
  // More than shownMatches on a page: the rest are counted, not listed.
  await search("o");
  const keys = [...view.root.querySelectorAll(".settings-hit")].find((x) => x.querySelector("button")!.textContent === "Keys")!;
  assert.equal(keys.querySelectorAll(".settings-matched").length, shownMatches);
  assert.match(keys.querySelector(".settings-more")!.textContent!, /^and \d+ more$/);
});

test("Settings search finds a setting by another word for it, and opens its page on it, marked", { timeout: 20000 }, async (t) => {
  assert.deepEqual(findSettings("theme"), [{ id: "general", matched: ["Accent"] }]);
  assert.deepEqual(findSettings("keybindings"), [{ id: "keys", matched: ["Keyboard shortcuts"] }]);
  assert.deepEqual(findSettings("format on save"), [{ id: "project", matched: ["Reformat files with the language server when they are saved"] }]);
  const { app } = await desk(t);
  const view = await mount(h(App.Provider, { value: app }, h(SettingsTab, {})));
  t.after(() => view.unmount());
  const field = view.root.querySelector<HTMLInputElement>('input[aria-label="Search settings"]')!;
  await settled(() => {
    field.value = "keep versions";
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await settled(() => field.dispatchEvent(new window.KeyboardEvent("keydown", { key: "Enter", bubbles: true }) as unknown as Event));
  await until(() => !!view.root.querySelector(".settings-body .is-found"));
  const found = view.root.querySelector(".settings-body .is-found")!;
  assert.match(found.textContent!, /^Keep versions for/);
  assert.ok(document.activeElement === found.querySelector("select"), "its control has the focus");
});

const key = (code: string, k: Partial<Key> = {}): Key => ({ code, key: code, altKey: false, ctrlKey: false, metaKey: false, shiftKey: false, ...k });

test("Ctrl+G, Cmd+L on a Mac, is Go to line in the installed app's window, and the browser's in a tab", () => {
  assert.deepEqual(actionFor(key("KeyG", { ctrlKey: true }), "editor", false, {}, true), { type: "goToLine" });
  assert.deepEqual(actionFor(key("KeyL", { metaKey: true }), "other", true, {}, true), { type: "goToLine" });
  assert.equal(actionFor(key("KeyG", { ctrlKey: true }), "editor", false, {}, false), undefined, "find next, in a browser tab");
  assert.equal(actionFor(key("KeyG", { ctrlKey: true }), "terminal", false, {}, true), undefined, "a terminal keeps Ctrl+G");
});

const press = (at: Element, k: { key: string; shiftKey?: boolean }) =>
  settled(() => at.dispatchEvent(new window.KeyboardEvent("keydown", { bubbles: true, cancelable: true, ...k }) as unknown as Event));

test("Esc in a pane puts the focus back in the editor, but not from a field or with a menu open", { timeout: 30000 }, async (t) => {
  const { app } = await desk(t);
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  await settled(() => app.openFile("a.ts"));
  await until(() => !!view.root.querySelector("main.groups [contenteditable=true]"));
  await until(() => !!view.root.querySelector('[data-pane="files"] .tree-row'));
  const row = view.root.querySelector<HTMLElement>('[data-pane="files"] .tree-row')!;
  row.focus();
  await press(row, { key: "Escape" });
  assert.ok(document.activeElement?.closest("main.groups .group-body"), "the focus is in the file's text");

  const field = document.createElement("input");
  view.root.querySelector('[data-pane="files"]')!.append(field);
  field.focus();
  await press(field, { key: "Escape" });
  assert.ok(document.activeElement === field, "a field keeps its Esc");
});

test("F6 and Shift+F6 move between the regions, back to where the focus was; the editor keeps Shift+F6", { timeout: 30000 }, async (t) => {
  assert.deepEqual(actionFor(key("F6", { key: "F6" }), "terminal", false), { type: "region", step: 1 });
  assert.deepEqual(actionFor(key("F6", { key: "F6", shiftKey: true }), "other", false), { type: "region", step: -1 });
  assert.equal(actionFor(key("F6", { key: "F6", shiftKey: true }), "editor", false), undefined, "Rename, in the editor");

  const { app } = await desk(t);
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  await settled(() => app.openFile("a.ts"));
  await until(() => !!view.root.querySelector("main.groups [contenteditable=true]"));
  await until(() => !!view.root.querySelector('[data-pane="files"] .tree-row'));
  const region = () => document.activeElement?.closest("header.toolbar, .stripe-bar, .dock-area, main.groups, footer.statusbar");
  const toolbarButton = view.root.querySelector<HTMLElement>("header.toolbar button")!;
  toolbarButton.focus();
  const seen: string[] = [];
  for (let i = 0; i < 5; i++) {
    await press(document.activeElement!, { key: "F6" });
    const r = region()!;
    seen.push(r.tagName === "MAIN" ? "editor" : r.matches(".stripe-bar") ? "stripe" : r.matches(".dock-area") ? "panes" : r.tagName === "FOOTER" ? "status bar" : "toolbar");
  }
  assert.deepEqual(seen, ["stripe", "panes", "editor", "status bar", "toolbar"]);
  assert.ok(document.activeElement === toolbarButton, "back where the focus was in the toolbar");
  await press(document.activeElement!, { key: "F6", shiftKey: true });
  assert.equal(region()?.tagName, "FOOTER");
});

test("the Notifications dialog lists the notices this window showed, newest first, and a session's opens it", { timeout: 20000 }, async (t) => {
  const many = Array.from({ length: 40 }, (_, i) => ({ text: `n${i}`, at: new Date() })).reduce((l, n) => addNotice(l, n), [] as ReturnType<typeof addNotice>);
  assert.equal(many.length, 30, "bounded");
  assert.equal(many[0]!.text, "n39");
  assert.ok(addNotice(many, { text: "n39", at: new Date() }) === many, "a repeat of the newest is not listed twice");

  const { host, p, app } = await desk(t);
  const s = host.addSession(p.id, "Moves", { state: "waiting" });
  await settled(() => app.loadSessions());
  app.say("Pushed 2 repositories.");
  app.store.set({ toast: { title: "Flockdeck", text: "Moves is waiting", sessionId: s.id, waiting: true } });
  let closed = 0;
  const view = await mount(h(App.Provider, { value: app }, h(NotificationsDialog, { onClose: () => closed++ })));
  t.after(() => view.unmount());
  const items = [...view.root.querySelectorAll(".recent-notices-list li")].map((li) => li.textContent ?? "");
  assert.equal(items.length, 2);
  assert.match(items[0]!, /Moves is waiting$/);
  assert.match(items[1]!, /Pushed 2 repositories\.$/);
  await settled(() => view.root.querySelector<HTMLButtonElement>(".recent-notices-list button")!.click());
  assert.equal(closed, 1);
  assert.ok(app.activeTab()?.kind === "session");
});

test("a terminal finds file paths with their line and column, and not inside a web address", () => {
  const line = "src/a.ts:12:5 error, see ./lib/b.go:3 and /o/api/main.go then https://x.y/c.ts or v1.2";
  assert.deepEqual(
    pathsIn(line).map((f) => [f.path, f.line, f.col]),
    [
      ["src/a.ts", 12, 5],
      ["./lib/b.go", 3, undefined],
      ["/o/api/main.go", undefined, undefined],
      ["v1.2", undefined, undefined],
    ],
  );
  const [first] = pathsIn(line);
  assert.equal(line.slice(first!.start, first!.end), "src/a.ts:12:5");
});

test("a terminal reads the line and column as other tools print them, and Windows paths", () => {
  const found = (line: string) => pathsIn(line).map((f) => [f.path, f.line, f.col, line.slice(f.start, f.end)]);
  assert.deepEqual(found("src/app.ts(12,5): error TS2322"), [["src/app.ts", 12, 5, "src/app.ts(12,5)"]], "tsc and MSBuild");
  assert.deepEqual(found('  File "/o/tool.py", line 40, in main'), [["/o/tool.py", 40, undefined, "/o/tool.py"]], "a Python traceback links the path alone");
  assert.deepEqual(found(".\\cmd\\main.go:5:2: undefined: x"), [["./cmd/main.go", 5, 2, ".\\cmd\\main.go:5:2"]], "go on Windows");
  assert.deepEqual(found("at C:\\o\\api\\main.go:9"), [["C:/o/api/main.go", 9, undefined, "C:\\o\\api\\main.go:9"]]);
});

test("a path is a file of the first checkout that lists it: the session's, then the one on screen, then the project", async () => {
  const lists: Record<string, string[]> = { "/o/api": ["main.go"], "": ["api/main.go", "README.md"] };
  const names = async (c: string) => new Set(lists[c] ?? []);
  assert.deepEqual(await findFile("main.go", ["/o/api", ""], "/o", names), { checkout: "/o/api", path: "main.go" });
  assert.deepEqual(await findFile("api/main.go", ["/o/api", ""], "/o", names), { checkout: "", path: "api/main.go" });
  assert.deepEqual(await findFile("/o/api/main.go", ["/o/api", ""], "/o", names), { checkout: "/o/api", path: "main.go" });
  assert.deepEqual(await findFile("./README.md", [""], "/o", names), { checkout: "", path: "README.md" });
  assert.equal(await findFile("v1.2", ["/o/api", ""], "/o", names), undefined, "text that only looks like a path is not linked");
  assert.equal(await findFile("/etc/hosts.txt", [""], "/o", names), undefined);
  // A Windows host gives its folders with backslashes, and a tool may print the drive in either case.
  assert.deepEqual(await findFile("c:/o/api/main.go", ["", "C:\\o\\api"], "C:\\o", names), { checkout: "", path: "api/main.go" });
  assert.equal(await findFile("D:/o/api/main.go", [""], "C:\\o", names), undefined);
});

test("Ctrl+click on a project file's path in a terminal opens it at its line", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  const open = fileOpener(app, "t1");
  assert.equal(await open({ start: 0, end: 0, url: "", path: "nope.ts" }), undefined);
  const go = await open({ start: 0, end: 9, url: "src/b.ts:1", path: "src/b.ts", line: 1, col: 2 });
  assert.ok(go);
  await settled(() => go());
  const tab = app.activeTab();
  assert.ok(tab?.kind === "file" && tab.path === "src/b.ts" && tab.line === 1 && tab.col === 2);
});

test("Reopen closed tab brings back the tab closed last, and Search lists the closed tabs even with none open", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  assert.equal(reopenItem(app).disabled, true, "nothing closed yet");
  await settled(() => app.openFile("a.ts"));
  await settled(() => app.openFile("src/b.ts"));
  await settled(() => app.close(app.activeTabId()!));
  await settled(() => app.close(app.activeTabId()!));
  assert.equal(app.activeTab(), undefined);
  assert.equal(reopenItem(app).hint, "a.ts", "the menu names the tab it brings back");

  app.store.set({ command: { chip: "Actions", query: "Reopen" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".command-row").length > 0);
  const labels = [...view.root.querySelectorAll(".command-row")].map((r) => r.children[1]!.textContent);
  assert.deepEqual(labels, ["Reopen a.ts", "Reopen b.ts"]);

  await settled(() => reopenItem(app).run());
  const tab = app.activeTab();
  assert.ok(tab?.kind === "file" && tab.path === "a.ts");
  assert.equal(reopenItem(app).hint, "b.ts", "a tab reopened leaves the list");
});

test("a lead's tab says what its helpers do, names one waiting for the person, and opens it", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const lead = host.addSession(p.id, "Lead", { state: "idle" });
  host.addSession(p.id, "api", { parentId: lead.id, state: "working" });
  const web = host.addSession(p.id, "web", { parentId: lead.id, state: "waiting", waitingFor: "permission", tool: "Bash" });
  host.addSession(p.id, "docs", { parentId: lead.id, state: "idle" });
  host.addSession(p.id, "old", { parentId: lead.id, state: "exited" });
  const app = deskController(createClient(host.connect), memoryStorage(), 1400);
  t.after(() => app.dispose());
  await until(() => app.state.sessions?.length === 5);
  const view = await mount(h(App.Provider, { value: app }, h(SessionTab, { sessionId: lead.id })));
  t.after(() => view.unmount());
  await until(() => /3 helpers running/.test(view.root.textContent!));
  assert.match(view.root.textContent!, /3 helpers running: web waiting: Bash, which only you can answer, 1 working, 1 at rest/);
  const open = [...view.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === "Open web")!;
  await settled(() => open.click());
  assert.deepEqual(app.activeTab(), { kind: "session", sessionId: web.id });
  // A session with no helpers says nothing of them.
  const plain = render(h(App.Provider, { value: app }, h(SessionTab, { sessionId: web.id })));
  assert.doesNotMatch(plain, /helpers? running/);
});

test("a remote window's tab is titled with its machine, and its Remote chip says that it leaves it", { timeout: 20000 }, async (t) => {
  const { Controller } = await import("../src/app/controller.ts");
  const { RemoteContext } = await import("../src/devices/Remote.tsx");
  const { RemoteChip } = await import("../src/devices/RemoteChip.tsx");
  const host = new FakeHost();
  host.machine = "build-01";
  const p = host.addProject("orchard", "/o");
  host.addSession(p.id, "Moves", { state: "waiting" });
  const app = new Controller(createClient(host.connect), memoryStorage(), 1440, "build-01");
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.conn.status === "connected" && app.state.sessions !== undefined);
  await until(() => window.document.title === "(1) build-01 · Flockdeck");
  let left = 0;
  const view = await mount(h(App.Provider, { value: app }, h(RemoteContext.Provider, { value: { machineId: "m1", leave: () => left++, forget: () => {}, trouble: undefined } }, h(RemoteChip, {}))));
  t.after(() => view.unmount());
  const chip = view.root.querySelector<HTMLButtonElement>(".chip-remote")!;
  assert.equal(chip.title, "Leave build-01 and choose another machine");
  chip.click();
  assert.equal(left, 1);
});

test("a first connection that fails says so until one works, not Connecting again at each retry", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.down = true;
  const app = deskController(createClient(host.connect, { backoff: [0.05] }), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  const text = () => view.root.textContent ?? "";
  await until(() => text().includes("Cannot reach Flockdeck on"));
  // Each retry passes through connecting; what is said, and Try again, stay.
  const seen: string[] = [];
  const watch = new window.MutationObserver(() => seen.push(text() + (view.root.querySelector("button") ? "" : " (no button)")));
  watch.observe(view.root as unknown as Parameters<typeof watch.observe>[0], { subtree: true, childList: true, characterData: true, attributes: true });
  await new Promise((r) => setTimeout(r, 600));
  watch.disconnect();
  assert.ok(seen.length > 0, "retries changed the page");
  assert.deepEqual(seen.filter((s) => !s.includes("Cannot reach Flockdeck on") || s.includes("(no button)")), []);
  host.down = false;
  await until(() => !text().includes("Cannot reach Flockdeck on"));
});

test("a session tab's Attach images picks several at once, as the phone's does", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const m = host.addSession(p.id, "Moves", { state: "idle" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.sessions !== undefined);
  const html = render(h(App.Provider, { value: app }, h(SessionTab, { sessionId: m.id })));
  assert.match(html, />Attach images</);
  assert.match(html, /<input type="file" hidden multiple accept=/);
});

test("a push tap on a laptop paired as a device opens on the desk what the phone opens: the one waiting session, then the team", { timeout: 30000 }, async (t) => {
  const sw = new (window as unknown as { EventTarget: typeof EventTarget }).EventTarget();
  Object.defineProperty(navigator, "serviceWorker", { value: sw, configurable: true });
  t.after(() => Object.defineProperty(navigator, "serviceWorker", { value: undefined, configurable: true }));
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "one\n" });
  const s = host.addSession(p.id, "Prunes", { state: "waiting", waitingFor: "permission", tool: "Bash" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  // Drawn before the sessions are known, as a page a tap opened is.
  const view = await mount(h(App.Provider, { value: app }, h(Shell, { fromPush: true })));
  t.after(() => view.unmount());
  const front = () => app.state.layout.groups.flatMap((g) => g.tabs.filter((_, i) => i === g.active));
  await until(() => front().some((x) => x.kind === "session" && x.sessionId === s.id));
  // With the window open, a tap comes from the worker: two helpers just finished.
  await settled(() => host.setSession(s.id, { state: "idle" }));
  const now = new Date().toISOString();
  host.emit("session.changed", host.addSession(p.id, "Lint", { state: "finished", parentId: s.id, stateSince: now }));
  host.emit("session.changed", host.addSession(p.id, "Docs", { state: "finished", parentId: s.id, stateSince: now }));
  await until(() => app.state.sessions?.length === 3);
  await settled(() => sw.dispatchEvent(new window.MessageEvent("message", { data: "flockdeck-push-tap" }) as unknown as Event));
  await until(() => front().some((x) => x.kind === "team"));
});
