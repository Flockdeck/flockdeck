// The desk review: links in a terminal, Go to line, tabs of files with the
// same name, the toolbar's pickers, a session's state, and Settings search.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { render } from "preact-render-to-string";
import type { ILink, ILinkProvider, Terminal } from "@xterm/xterm";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { opens, urlsIn, watchLinks } from "../src/term/links.ts";
import { CommandBox } from "../src/search/CommandBox.tsx";
import { StatusBar } from "../src/app/StatusBar.tsx";
import { fileTabNames } from "../src/app/TabStrip.tsx";
import { Chip } from "../src/controls/index.ts";
import { SessionTab } from "../src/sessions/SessionTab.tsx";
import { findSettings, SettingsTab } from "../src/settings/Settings.tsx";
import { mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

async function desk(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "one\ntwo\nthree\n" });
  const app = new Controller(createClient(host.connect), memoryStorage());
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
    registerLinkProvider: (p: ILinkProvider) => ((provider = p), { dispose() {} }),
    buffer: { active: { getLine: () => ({ translateToString: () => "go to https://example.com now" }) } },
  } as unknown as Terminal;
  const opened: string[] = [];
  const { handler } = watchLinks(term, false, (u) => void opened.push(u));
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
  assert.ok(opens(click(false, true), true) && !opens(click(true), true), "Cmd on a Mac, where Ctrl+click is a right click");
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

test("the toolbar's project and branch pickers say what they are and that they open a menu", () => {
  const html = render(h(Chip, { label: "Project orchard", menu: true, children: "orchard ▾" }));
  assert.match(html, /aria-label="Project orchard"/);
  assert.match(html, /aria-haspopup="menu"/);
});

test("a session's state is said as it changes, and an ended session offers Resume once", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "exited" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  await until(() => app.state.sessions !== undefined);
  const html = render(h(App.Provider, { value: app }, h(SessionTab, { sessionId: s.id })));
  assert.match(html, /role="status" class="session-state/);
  assert.equal(html.match(/>Resume</g)?.length, 1);
  app.dispose();
});

test("Settings search narrows the pages to those with a matching setting, and Enter opens the first", { timeout: 20000 }, async (t) => {
  assert.deepEqual(findSettings("scrollback").map((f) => f.id), ["general"]);
  assert.deepEqual(findSettings("scrollback")[0]!.matched, ["Scrollback"]);
  assert.equal(findSettings("").length, findSettings("  ").length);
  assert.deepEqual(findSettings("zzzz"), []);

  const { app } = await desk(t);
  const view = await mount(h(App.Provider, { value: app }, h(SettingsTab, {})));
  t.after(() => view.unmount());
  const field = view.root.querySelector<HTMLInputElement>('input[aria-label="Search settings"]')!;
  await settled(() => {
    field.value = "reset layout";
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  const nav = [...view.root.querySelectorAll(".settings-nav button")].map((b) => b.textContent);
  assert.deepEqual(nav, ["GeneralReset layout"]);
  await settled(() => {
    field.value = "zzzz";
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  assert.match(view.root.querySelector(".settings-nav")!.textContent!, /No settings match "zzzz"\./);
});
