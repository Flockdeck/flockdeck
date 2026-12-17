// What a remote device or the phone layout reaches of the desk's features,
// behind the same gates for each role: terminal links opened with a tap, a
// terminal's file link on the phone, the phone's recent notices, search and
// branch summaries.
// Imported first: it gives the components below a DOM.
import { mount, settled, until, window } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { ILink, ILinkProvider, Terminal } from "@xterm/xterm";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { linkClicks, opens, watchFileLinks, watchLinks } from "../src/term/links.ts";
import { fileOpener } from "../src/term/files.ts";
import { methodRoles } from "../../proto/ts/proto.ts";
import { Search } from "../src/phone/files/Search.tsx";
import { Review } from "../src/phone/review/Review.tsx";
import { SessionBranch } from "../src/sessions/SessionBranch.tsx";

const oneLine = (text: string, onProvider: (p: ILinkProvider) => void) =>
  ({
    cols: 80,
    registerLinkProvider: (p: ILinkProvider) => (onProvider(p), { dispose() {} }),
    buffer: { active: { getLine: (y: number) => (y === 0 ? { translateToString: () => text } : undefined) } },
  }) as unknown as Terminal;

const tap = { ctrlKey: false, metaKey: false } as MouseEvent;

// A phone, or a tablet showing the full IDE, has no Ctrl or Cmd to hold.
test("on a touch screen a tap opens a terminal's web address or file, with no key held", async (t) => {
  const touch = { mac: false, touch: true };
  let web: ILinkProvider | undefined;
  const opened: string[] = [];
  const { handler } = watchLinks(oneLine("see https://example.com", (p) => (web = p)), touch, (u) => void opened.push(u));
  let links: ILink[] | undefined;
  web!.provideLinks(1, (l) => (links = l));
  links![0]!.activate(tap, links![0]!.text);
  handler.activate(tap, "https://flockdeck.example/docs", links![0]!.range);
  assert.deepEqual(opened, ["https://example.com", "https://flockdeck.example/docs"]);
  const shown = { title: "" };
  links![0]!.hover?.({ target: shown } as unknown as MouseEvent, links![0]!.text);
  assert.equal(shown.title, "Tap to open");

  let files: ILinkProvider | undefined;
  let went = 0;
  watchFileLinks(oneLine("error in src/b.ts:1", (p) => (files = p)), touch, async () => () => void went++);
  const fileLinks = await new Promise<ILink[] | undefined>((done) => files!.provideLinks(1, done));
  fileLinks![0]!.activate(tap, fileLinks![0]!.text);
  assert.equal(went, 1);

  assert.equal(opens(tap, { mac: false, touch: false }), false, "with a mouse a plain click still selects");
  const matchMedia = window.matchMedia;
  t.after(() => (window.matchMedia = matchMedia));
  for (const coarse of [true, false]) {
    window.matchMedia = ((q: string) => ({ matches: q === "(pointer: coarse)" && coarse })) as unknown as typeof window.matchMedia;
    assert.deepEqual(linkClicks(true), { mac: true, touch: coarse });
  }
});

async function phoneWithSession(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "one\n", "src/b.ts": "b\n" });
  const s = host.addSession(p.id, "Moves", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.sessions?.length);
  await settled(() => app.switchProject(p.id));
  return { host, p, s, app };
}

// The phone has no desk editor to open a file in: the link opens the file on
// its Files tab, in the checkout the terminal found it in.
test("on the phone a terminal's file link opens the file on the Files tab", { timeout: 30000 }, async (t) => {
  const { Adaptive } = await import("../src/phone/app/Adaptive.tsx");
  const { s, app } = await phoneWithSession(t);
  const view = await mount(h(App.Provider, { value: app }, h(Adaptive, { desk: () => null })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".phone-tabs"));
  const go = await fileOpener(app, s.termId!)({ start: 0, end: 10, url: "src/b.ts:1", path: "src/b.ts", line: 1 });
  assert.ok(go, "the path is a file of the project");
  await settled(() => go());
  await until(() => view.root.querySelector(".phone-head h1")?.textContent === "b.ts");
  const current = view.root.querySelector(".phone-tabs [aria-current=page]");
  assert.equal(current?.textContent, "Files");
  assert.equal(app.activeTab(), undefined, "nothing opened in the desk's editor, which the phone does not draw");

  // Where the file is, as the terminal found it, goes with it.
  const got: unknown[] = [];
  app.onOpenFile = (f) => void got.push(f);
  await settled(() => go());
  assert.deepEqual(got, [{ checkout: "", path: "src/b.ts", line: 1 }]);
});

// The desk lists its notices in the Notifications dialog, from the status
// bar; the phone has no status bar, so More lists them, and one about a
// session opens it on the phone's own screen.
test("the phone's More lists the recent notices, and one about a session opens it the phone's way", { timeout: 20000 }, async (t) => {
  const { More } = await import("../src/phone/more/More.tsx");
  const { s, app } = await phoneWithSession(t);
  app.store.set({ toast: { title: "Flockdeck", text: "Moves is waiting", sessionId: s.id, waiting: true } });
  const opened: string[] = [];
  app.onNotificationClick = (id) => void opened.push(id);
  const view = await mount(h(App.Provider, { value: app }, h(More, { onWhatsNew: () => {} })));
  t.after(() => view.unmount());
  const item = view.root.querySelector<HTMLButtonElement>(".recent-notices-list button");
  assert.equal(item?.textContent, "Moves is waiting");
  await settled(() => item!.click());
  assert.deepEqual(opened, [s.id]);
});

// The desk's session header has Interrupt; the phone's terminal had only an
// Esc key, which does not say what it does to Claude.
test("the phone's session tools have Interrupt, which sends Esc to the session's terminal", { timeout: 20000 }, async (t) => {
  const { PhoneTerminal } = await import("../src/phone/term/PhoneTerminal.tsx");
  const { host, s, app } = await phoneWithSession(t);
  const view = await mount(h(App.Provider, { value: app }, h(PhoneTerminal, { session: s })));
  t.after(() => view.unmount());
  const interrupt = () => [...view.root.querySelectorAll("button")].find((b) => b.textContent === "Interrupt");
  await until(() => !!interrupt());
  await settled(() => interrupt()!.click());
  await until(() => host.terminals.get(s.termId!)!.input === "\x1b");
  // As on the desk, it is dimmed with why while Claude is not working.
  await settled(() => host.setSession(s.id, { state: "idle" }));
  const idle = app.state.sessions!.find((x) => x.id === s.id)!;
  const again = await mount(h(App.Provider, { value: app }, h(PhoneTerminal, { session: idle })));
  t.after(() => again.unmount());
  const dimmed = [...again.root.querySelectorAll("button")].find((b) => b.textContent === "Interrupt")!;
  assert.equal(dimmed.getAttribute("aria-disabled"), "true");
  assert.match(again.root.textContent!, /Claude is not working/);
});

test("the phone's Attach photos takes several at once, says Uploading... until they are all in Claude's input, and puts them in the order picked", { timeout: 20000 }, async (t) => {
  const { PhoneTerminal } = await import("../src/phone/term/PhoneTerminal.tsx");
  const { host, s, app } = await phoneWithSession(t);
  const view = await mount(h(App.Provider, { value: app }, h(PhoneTerminal, { session: s })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("input[type=file]"));
  host.holding.add("sessions.attachImage");
  const picker = view.root.querySelector<HTMLInputElement>("input[type=file]")!;
  assert.ok(picker.multiple, "the picker takes several photos");
  const png = (name: string) => new File([new Uint8Array([137, 80, 78, 71])], name, { type: "image/png" });
  Object.defineProperty(picker, "files", { configurable: true, value: [png("shot.png"), png("next.png")] });
  await settled(() => picker.dispatchEvent(new window.Event("change", { bubbles: true }) as unknown as Event));
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Uploading..."));
  await settled(() => host.release());
  await until(() => host.terminals.get(s.termId!)!.input.includes("/tmp/images/next.png"));
  const typed = host.terminals.get(s.termId!)!.input;
  assert.ok(typed.indexOf("/tmp/images/shot.png") >= 0 && typed.indexOf("/tmp/images/shot.png") < typed.indexOf("/tmp/images/next.png"), typed);
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Attach photos"));
  // The path shows only in the terminal: a screen reader is told it went in.
  const { said } = await import("../src/app/spoken.ts");
  await until(() => said.get().text === "next.png attached: its path is in Claude's prompt");
});

test("the phone's search takes the project's file mask, and shows file names spelled out", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "needle\n", "b‮.md": "needle\n" });
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => !!app.state.projects);
  app.store.set({ projectId: p.id });
  let query = "";
  const draw = () => h(App.Provider, { value: app }, h(Search, { query, onQuery: () => {}, onOpen: () => {} }));
  const view = await mount(draw());
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("b\\u{202e}.md"));
  const mask = view.root.querySelector<HTMLInputElement>("input[aria-label='File mask']")!;
  assert.ok(mask, "the phone has the desk's mask field");
  await settled(() => {
    mask.value = "*.ts";
    mask.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  query = "needle";
  await view.unmount();
  const again = await mount(draw());
  t.after(() => again.unmount());
  await until(() => host.calls.some((c) => c.method === "files.search" && c.params.query === "needle"));
  assert.equal(host.calls.findLast((c) => c.method === "files.search")!.params.mask, "*.ts");
});

test("a watching device's branch summary offers neither the diff nor the merge, which are an owner's", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.role = "watch";
  const s = host.addSession(p.id, "Fixes", { checkout: "/work/orchard-wt/side" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.sessions);
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(SessionBranch, { sessionId: s.id })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".branch-summary"));
  const labels = [...view.root.querySelectorAll("button")].map((b) => b.textContent);
  assert.equal(labels.includes("Review"), false);
  assert.equal(labels.includes("Merge..."), false);
});

test("the phone names the branches that can land first, as Worktrees does", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/o", { "a.ts": "a" });
  host.worktrees.push({ path: "/o-wt/alpha", branch: "alpha", ahead: 1 }, { path: "/o-wt/beta", branch: "beta", ahead: 1 });
  host.order = [
    { path: "/o-wt/alpha", clean: true, breaks: [{ path: "/o-wt/beta", files: ["shared.txt"] }] },
    { path: "/o-wt/beta", clean: true },
  ];
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, h(Review, { onOpen: () => undefined })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".phone-tree").length === 2);
  assert.match(view.root.textContent!, /Can land first, breaking no other branch: beta\./);
});

// A remote desk is this window through the relay: the host gates each call
// by the device's role from this table alone, as at the machine. Changing a
// role changes who can do the action, on every device at once.
test("each host method a v1.0.11 action calls needs the same role from every device", () => {
  const used = {
    // Read by a watcher too.
    "vcs.branchSummary": "watch",
    "checks.get": "watch",
    "vcs.branches": "watch",
    "files.search": "watch",
    // An owner's.
    "vcs.worktrees.list": "owner",
    "vcs.worktrees.create": "owner",
    "vcs.worktrees.remove": "owner",
    "vcs.worktrees.ignored": "owner",
    "vcs.worktrees.prune": "owner",
    "vcs.integrate": "owner",
    "vcs.mergePreview": "owner",
    "vcs.merge": "owner",
    "vcs.undoHunk": "owner",
    "vcs.resolve": "owner",
    "review.markSent": "owner",
    "review.resolveComments": "owner",
    "files.replace": "owner",
  } as const;
  assert.deepEqual(Object.fromEntries(Object.keys(used).map((m) => [m, methodRoles[m as keyof typeof methodRoles]])), used);
});

test("a key the phone could not send says why above the terminal, and a screen reader is told it", { timeout: 20000 }, async (t) => {
  const { PhoneTerminal } = await import("../src/phone/term/PhoneTerminal.tsx");
  const { said } = await import("../src/app/spoken.ts");
  const { host, s, app } = await phoneWithSession(t);
  const view = await mount(h(App.Provider, { value: app }, h(PhoneTerminal, { session: s })));
  t.after(() => view.unmount());
  const esc = () => view.root.querySelector<HTMLButtonElement>('.phone-keys button[aria-label="Escape"]');
  await until(() => !!esc() && !esc()!.disabled);
  host.failing.add("term.input");
  await settled(() => esc()!.click());
  await until(() => !!view.root.querySelector(".phone-term .placeholder"));
  const shown = view.root.querySelector(".phone-term .placeholder")!.textContent!;
  await until(() => said.get().text === shown);
});

test("the phone's Files says when the project's folder is not there any more, and what to do", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.ts": "" });
  host.gone.add(p.id);
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => !!app.state.projects);
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(Search, { query: "", onQuery: () => {}, onOpen: () => {} })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("is not there any more"));
  assert.match(view.root.textContent!, /\/work\/orchard is not there any more\. Put the folder back, or close the project in Projects on the machine\./);
});
