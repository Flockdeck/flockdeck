// The Settings pages as a whole: whose settings each page holds, what a Watch
// device is told, words Search finds on the page, and screen reader mode as
// each device's own.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { EditorSettings, General, KeysSettings, TerminalPage } from "../src/settings/General.tsx";
import { ProjectSettings } from "../src/settings/ProjectSettings.tsx";
import { modelHint } from "../src/providers/RunsOn.tsx";
import { deviceNote, screenReaderHint } from "../src/settings/Row.tsx";
import { Updates } from "../src/settings/Updates.tsx";
import { button } from "./dom.ts";
import { KeptBy, settingElement } from "../src/settings/Settings.tsx";
import { pages } from "../src/settings/pages.tsx";
import { fakeDesk } from "./fakedesk.ts";
import { mount, settled, until } from "./dom.ts";

const words = (root: HTMLElement) => root.textContent!.replace(/\s+/g, " ");
const switchNamed = (root: HTMLElement, name: string) =>
  [...root.querySelectorAll<HTMLInputElement>('input[role="switch"]')].find((i) => i.parentElement!.textContent === name);

test("each page says whose settings it holds: this device's, or the host's, which a Watch device sees and cannot change", async (t) => {
  assert.deepEqual(pages.filter((p) => p.keptBy === "device").map((p) => p.id), ["notifications"]);
  const host = new FakeHost();
  host.role = "watch";
  const watcher = deskController(createClient(host.connect), memoryStorage());
  t.after(() => watcher.dispose());
  await until(() => watcher.state.conn.status === "connected");
  const hostPage = await mount(h(App.Provider, { value: watcher }, h(KeptBy, { keptBy: "host" })));
  t.after(() => hostPage.unmount());
  await settled();
  // With the way to change them: make this device an Owner, and where.
  assert.equal(
    hostPage.root.querySelector(".banner")?.textContent,
    "You can see these settings for build-01. Only an Owner device can change them.To act from this device, make it an Owner: on build-01 or an Owner device, open Settings > Devices and choose Make Owner.",
  );
  const devicePage = await mount(h(App.Provider, { value: watcher }, h(KeptBy, { keptBy: "device" })));
  t.after(() => devicePage.unmount());
  assert.match(words(devicePage.root), /Kept on this device\. Each device has its own\./);
  assert.ok(devicePage.root.querySelector(".banner") === null);
  // A page with some settings kept on this device, which a Watch device can change, says so.
  const mixedPage = await mount(h(App.Provider, { value: watcher }, h(KeptBy, { keptBy: "host", allProjects: true, someOnDevice: true })));
  t.after(() => mixedPage.unmount());
  assert.ok(mixedPage.root.querySelector(".banner")?.textContent?.startsWith("You can see these settings for build-01. Only an Owner device can change them, apart from those kept on this device."));

  // An Owner device is told nothing above the host's pages.
  const { app, done } = await fakeDesk();
  t.after(done);
  const owner = await mount(h(App.Provider, { value: app }, h(KeptBy, { keptBy: "host" })));
  t.after(() => owner.unmount());
  assert.equal(owner.root.textContent, "");
});

test("a page of settings says whether they are this project's or every project's", async (t) => {
  const { app, p, done } = await fakeDesk();
  t.after(done);
  await settled(() => app.switchProject(p.id));
  assert.deepEqual(pages.filter((x) => x.keptBy === "project").map((x) => x.id), ["project"]);
  assert.deepEqual(pages.filter((x) => x.allProjects).map((x) => x.id), ["general", "editor", "terminal", "keys", "templates", "providers"]);
  const project = await mount(h(App.Provider, { value: app }, h(KeptBy, { keptBy: "project" })));
  t.after(() => project.unmount());
  assert.equal(words(project.root), `Kept for orchard on ${app.machine}, for every device. Other projects have their own.`);
  const every = await mount(h(App.Provider, { value: app }, h(KeptBy, { keptBy: "host", allProjects: true })));
  t.after(() => every.unmount());
  assert.equal(words(every.root), `Kept on ${app.machine} for every project, and the same on every device.`);
  // A page with rows kept by each device says so above, and each such row says so itself.
  assert.deepEqual(pages.filter((x) => x.someOnDevice).map((x) => x.id), ["general", "terminal"]);
  const mixed = await mount(h(App.Provider, { value: app }, h(KeptBy, { keptBy: "host", allProjects: true, someOnDevice: true })));
  t.after(() => mixed.unmount());
  assert.equal(words(mixed.root), `Kept on ${app.machine} for every project, and the same on every device, apart from those that say they are kept on this device.`);
  const general = await mount(h(App.Provider, { value: app }, h(General, null)));
  t.after(() => general.unmount());
  assert.ok(words(general.root).includes(`Move to in its Options menu. ${deviceNote}`), "Layout says it is this device's");
  assert.ok(screenReaderHint.endsWith(deviceNote));
});

test("General shows every word Search finds for it, has no row that cannot change, and runs from common to rare", async (t) => {
  const { app, done } = await fakeDesk();
  t.after(done);
  const view = await mount(h(App.Provider, { value: app }, h(General, null)));
  t.after(() => view.unmount());
  await until(() => /Start Flockdeck when you sign in/.test(view.root.textContent!));
  const text = words(view.root);
  for (const term of pages.find((p) => p.id === "general")!.settings) assert.ok(text.includes(term), `Search finds "${term}" but General does not show it`);
  // A row with one value changes nothing.
  for (const gone of ["Theme", "Keymap", "Red Hat Mono"]) assert.ok(!text.includes(gone), gone);
  const headings = [...view.root.querySelectorAll("h3")].map((x) => x.textContent);
  assert.deepEqual(headings, ["Appearance", "Layout", "Startup", "Sessions", "Local history"]);
});

test("Editor, Terminal and Keys each show every word Search finds for them", async (t) => {
  const { app, done } = await fakeDesk();
  t.after(done);
  for (const [id, Page] of [["editor", EditorSettings], ["terminal", TerminalPage], ["keys", KeysSettings]] as const) {
    const view = await mount(h(App.Provider, { value: app }, h(Page, null)));
    await settled();
    const text = words(view.root);
    for (const term of pages.find((p) => p.id === id)!.settings) assert.ok(text.includes(term), `Search finds "${term}" but ${id} does not show it`);
    await view.unmount();
  }
});

test("This project shows every word Search finds for it, and its switches say what they do", async (t) => {
  const { app, p, done } = await fakeDesk();
  t.after(done);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(ProjectSettings, null)));
  t.after(() => view.unmount());
  await until(() => /Model for new sessions/.test(view.root.textContent!));
  for (const term of pages.find((x) => x.id === "project")!.settings) assert.ok(words(view.root).includes(term), term);
  const model = [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Model for new sessions")!;
  const select = document.getElementById(model.getAttribute("for")!)!;
  assert.equal(document.getElementById(select.getAttribute("aria-describedby")!)!.textContent, modelHint);
  assert.match(modelHint, /^Claude's own default is .* Sessions already running keep the model they started with\.$/);
  const ask = switchNamed(view.root, "Ask before a session starts a helper")!;
  assert.match(document.getElementById(ask.getAttribute("aria-describedby")!)!.textContent!, /starts its helpers without asking you/);
});

test("screen reader mode is this device's own: a Watch device turns it on, it is kept here, and the host is not asked", async (t) => {
  const host = new FakeHost();
  host.role = "watch";
  const storage = memoryStorage();
  const watcher = deskController(createClient(host.connect), storage);
  t.after(() => watcher.dispose());
  await until(() => watcher.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: watcher }, h(TerminalPage, null)));
  t.after(() => view.unmount());
  await until(() => !!switchNamed(view.root, "Screen reader mode"));
  const reader = () => switchNamed(view.root, "Screen reader mode")!;
  assert.equal(reader().disabled, false, "a Watch device can change its own");
  assert.equal(document.getElementById(reader().getAttribute("aria-describedby")!)!.textContent, `${screenReaderHint} Off by default.`);
  const sets = () => host.calls.filter((c) => c.method === "settings.set").length;
  await settled(() => reader().click());
  assert.equal(watcher.state.screenReader, true);
  assert.equal(sets(), 0);
  // The next window on this device starts with it on.
  const next = deskController(createClient(host.connect), storage);
  t.after(() => next.dispose());
  assert.equal(next.state.screenReader, true);
  await settled(() => reader().click());
  const third = deskController(createClient(host.connect), storage);
  t.after(() => third.dispose());
  assert.equal(third.state.screenReader, false);
});

test("This project with no project open offers to open one", async (t) => {
  const { app, done } = await fakeDesk();
  t.after(done);
  app.store.set({ projectId: undefined });
  const view = await mount(h(App.Provider, { value: app }, h(ProjectSettings, null)));
  t.after(() => view.unmount());
  assert.match(view.root.textContent!, /Open a project to change its settings\./);
  await settled(() => button(view.root, "Open a project").click());
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "projects")));
});

test("Updates that cannot be read say why, with Try again, in place of loading for ever", async (t) => {
  const { host, app, done } = await fakeDesk();
  t.after(done);
  host.failing.add("host.updateStatus");
  const view = await mount(h(App.Provider, { value: app }, h(Updates, null)));
  t.after(() => view.unmount());
  await until(() => /Could not read the version and updates/.test(view.root.textContent!));
  assert.match(view.root.textContent!, /The machine is busy/);
  host.failing.delete("host.updateStatus");
  await settled(() => button(view.root, "Try again").click());
  await until(() => /Check for updates/.test(view.root.textContent!));
});

test("each setting chosen from a list marks its default, so a changed one can be put back", async (t) => {
  const { app, done } = await fakeDesk();
  t.after(done);
  const view = await mount(h(App.Provider, { value: app }, [h(TerminalPage, null), h(General, null)]));
  t.after(() => view.unmount());
  await settled();
  const marked = (label: string) => {
    const l = [...view.root.querySelectorAll("label")].find((x) => x.textContent?.startsWith(label))!;
    const select = document.getElementById(l.htmlFor) as HTMLSelectElement;
    return [...select.options].filter((o) => o.textContent!.endsWith("(default)")).map((o) => o.textContent);
  };
  assert.deepEqual(marked("Font size"), ["12.5 (default)"]);
  assert.deepEqual(marked("Cursor"), ["Block, blinking (default)"]);
  assert.deepEqual(marked("Scrollback"), [`${(10000).toLocaleString()} lines (default)`]);
  assert.deepEqual(marked("Keep versions for"), ["30 days (default)"]);
  assert.deepEqual(marked("Space for versions"), ["256 MB (default)"]);
});

test("a fault on the host while reading updates says to try again and which error the log has", async (t) => {
  const { app, done } = await fakeDesk();
  t.after(done);
  const { HostError } = await import("../src/net/transport.ts");
  const call = app.transport.call.bind(app.transport);
  app.transport.call = ((m: never, p: never) =>
    m === "host.updateStatus" ? Promise.reject(new HostError("internal", "something went wrong", "ab12cd34")) : call(m, p)) as typeof app.transport.call;
  const view = await mount(h(App.Provider, { value: app }, h(Updates, null)));
  t.after(() => view.unmount());
  await until(() => /Could not read the version and updates/.test(view.root.textContent!));
  assert.match(view.root.textContent!, /Something went wrong on .+\. Try again\. If it happens again, the Flockdeck log, under Settings, Help and logs, has error ab12cd34/);
});

test("every switch in Settings says its default, as each list marks its own", async (t) => {
  const { app, p, done } = await fakeDesk();
  t.after(done);
  await settled(() => app.switchProject(p.id));
  const { NotificationSettings } = await import("../src/notify/Notifications.tsx");
  const said: Record<string, string> = {};
  for (const Page of [General, EditorSettings, TerminalPage, ProjectSettings, NotificationSettings]) {
    const view = await mount(h(App.Provider, { value: app }, h(Page, null)));
    for (let i = 0; i < 20; i++) await settled();
    for (const s of view.root.querySelectorAll<HTMLInputElement>('input[role="switch"]')) {
      const name = s.parentElement!.textContent!;
      // Whether Flockdeck starts at sign-in is the computer's, set when it was installed.
      if (name === "Start Flockdeck when you sign in" || /notification$/.test(name)) continue;
      said[name] = document.getElementById(s.getAttribute("aria-describedby") ?? "")?.textContent ?? "";
    }
    await view.unmount();
  }
  assert.ok(Object.keys(said).length >= 10, `${Object.keys(said).length} switches found`);
  for (const [name, hint] of Object.entries(said)) assert.match(hint, /(On|Off) by default\.$/, name);
  assert.match(said["Inlay hints"]!, /Off by default\.$/);
  assert.match(said["Sticky lines"]!, /On by default\.$/);
  assert.match(said["Ask before a session starts a helper"]!, /^Off, a manager session .* On by default\.$/);
});

test("the default accent is marked, as each list's default is", async (t) => {
  const { app, done } = await fakeDesk();
  t.after(done);
  const view = await mount(h(App.Provider, { value: app }, h(General, null)));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".swatch"));
  const names = [...view.root.querySelectorAll(".swatch")].map((b) => b.getAttribute("aria-label"));
  assert.deepEqual(names, ["Blue (default)", "Violet", "Teal"]);
});

test("a typed setting says once it is saved, until typed in again, and the js-debug path can go back to the PATH", async (t) => {
  const { app, host, done } = await fakeDesk();
  t.after(done);
  const view = await mount(h(App.Provider, { value: app }, h(EditorSettings, null)));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("input"));
  const field = (label: string) => {
    const l = [...view.root.querySelectorAll("label")].find((x) => x.textContent === label)!;
    return document.getElementById(l.htmlFor) as HTMLInputElement;
  };
  const type = (el: HTMLInputElement, v: string) => {
    el.value = v;
    el.dispatchEvent(new InputEvent("input", { bubbles: true }));
  };
  await settled(() => type(field("TODO words"), "TODO, NOTE"));
  await settled(() => button(view.root, "Save words").click());
  await until(() => words(view.root).includes("Saved. The TODO view lists these words."));
  assert.deepEqual(app.state.settings.todo, ["TODO", "NOTE"]);
  await settled(() => type(field("TODO words"), "TODO, NOTE, BUG"));
  assert.ok(!words(view.root).includes("Saved. The TODO view"), "typing again takes it back");

  await settled(() => type(field("js-debug path"), "/opt/js-debug/dapDebugServer.js"));
  await settled(() => button(view.root, "Save path").click());
  await until(() => app.state.settings.debug?.jsDebug === "/opt/js-debug/dapDebugServer.js");
  await until(() => words(view.root).includes("Saved. The next debug session uses it."));
  await settled(() => button(view.root, "Use the PATH").click());
  await until(() => app.state.settings.debug?.jsDebug === "");
  assert.ok(words(view.root).includes("Saved. The next debug session uses js-debug-adapter from the PATH."));
  assert.ok(host.calls.some((c) => c.method === "settings.set"));
});

test("a page's Restore defaults puts its host settings back, says every device has them, and Undo puts them back", async (t) => {
  const { app, host, done } = await fakeDesk();
  t.after(done);
  await app.saveSettings({ terminal: { fontSize: 16, scrollback: 50000, cursor: "bar", cursorBlink: false } });
  app.setScreenReader(true);
  const view = await mount(h(App.Provider, { value: app }, h(TerminalPage, null)));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("select"));
  await settled(() => button(view.root, "Restore this page's defaults").click());
  await until(() => host.settings.terminal.fontSize === 12.5);
  assert.deepEqual(host.settings.terminal, { fontSize: 12.5, scrollback: 10000, cursor: "block", cursorBlink: true });
  assert.equal(app.state.screenReader, true, "each device's own stays as it is");
  await until(() => words(view.root).includes(`Defaults restored, on every device that reaches ${app.machine}.`));
  assert.equal(button(view.root, "Restore this page's defaults").title, "These are the defaults");
  await settled(() => button(view.root, "Undo").click());
  await until(() => host.settings.terminal.fontSize === 16);
  assert.deepEqual(host.settings.terminal, { fontSize: 16, scrollback: 50000, cursor: "bar", cursorBlink: false });
});

/**
 * Rows a page shows only in some states, none of them this test's: with
 * Claude Code missing, providers or devices listed, push or remote access
 * set up, or in the installed app. A page's own name opens the page.
 */
const shownSometimes = new Set(["Install Claude Code", "Test", "System notification", "Push to this device", "Join code from another desktop", "Invite", "Make Owner", "Make Watch", "Revoke"]);

test("on every page, each setting Search finds is a row it can go to", { timeout: 60000 }, async (t) => {
  const { app, p, done } = await fakeDesk();
  t.after(done);
  await settled(() => app.switchProject(p.id));
  const missed: string[] = [];
  for (const page of pages) {
    const view = await mount(h(App.Provider, { value: app }, h(page.page, null)));
    // Pages load when first opened, and some read the host first.
    const last = page.settings[page.settings.length - 1]!;
    await until(() => !!settingElement(view.root, last) || view.root.textContent!.length > 0, 5000).catch(() => {});
    await settled();
    await new Promise((r) => setTimeout(r, 50));
    await settled();
    for (const term of page.settings) if (!shownSometimes.has(term) && term !== page.label && !settingElement(view.root, term)) missed.push(`${page.id}: ${term}`);
    await view.unmount();
  }
  assert.deepEqual(missed, []);
});

test("Search goes to a row whose name runs on past the words it found, but not to one where they are part of a word", () => {
  const root = document.createElement("div");
  root.innerHTML = '<div class="field"><label>Invite (optional)</label><input></div><button>Add provider...</button><b>Testing</b><b>Test Ollama</b>';
  assert.ok(settingElement(root, "Invite") === root.querySelector(".field"));
  assert.ok(settingElement(root, "Add provider") === root.querySelector("button"));
  assert.ok(settingElement(root, "Test") === root.querySelectorAll("b")[1], "Testing is not Test");
  root.innerHTML = '<b>Test Ollama</b><b>Test</b>';
  assert.ok(settingElement(root, "Test") === root.querySelectorAll("b")[1], "a row named exactly so comes first");
});

test("Updates says when a restart put off until idle comes and what goes in, and names a download by its version", async (t) => {
  const { app, done } = await fakeDesk();
  t.after(done);
  const call = app.transport.call.bind(app.transport);
  let phase = "waiting";
  app.transport.call = ((m: never, p: never) =>
    m === "host.updateStatus"
      ? Promise.resolve({ current: "ide-v0.10.2", versions: ["ide-v0.11.0", "ide-v0.10.2"], latest: "ide-v0.11.0", available: true, phase, staged: "ide-v0.11.0", working: 1, open: 1, local: true })
      : call(m, p)) as typeof app.transport.call;
  const view = await mount(h(App.Provider, { value: app }, h(Updates, null)));
  t.after(() => view.unmount());
  await until(() => /Will restart when idle/.test(view.root.textContent!));
  assert.match(view.root.textContent!, /Flockdeck restarts into 0\.11\.0 as soon as no session is working\./);
  view.unmount();
  phase = "installing";
  const again = await mount(h(App.Provider, { value: app }, h(Updates, null)));
  t.after(() => again.unmount());
  await until(() => /Downloading and verifying/.test(again.root.textContent!));
  assert.match(again.root.textContent!, /Downloading and verifying 0\.11\.0\.\.\./);
});

test("the desktop app's Quit question names the files with unsaved edits, which quitting leaves unsaved", async (t) => {
  const { app, p, done } = await fakeDesk();
  t.after(done);
  const { fileKey } = await import("../src/files/buffers.ts");
  const ref = { projectId: p.id, checkout: "", path: "a.txt" };
  await app.buffers.open(ref);
  app.buffers.edit(fileKey(ref), "two\n");
  app.askQuit();
  const view = await mount(h(App.Provider, { value: app }, h(Updates, null)));
  t.after(() => view.unmount());
  await until(() => /Quit Flockdeck on this machine\?/.test(document.body.textContent!));
  assert.match(document.body.textContent!, /1 file has unsaved edits, which cannot be saved once Flockdeck quits\. Cancel to save them first\./);
});

test("every setting's switch says whether it is on or off by default, so a changed one can be put back", async () => {
  const { readWebFile, webFiles } = await import("./webfiles.ts");
  // Not settings with a default of their own: Remote access is turned on to pair, and a
  // notification's default is what the browser or the desktop app allows.
  const own = ['label="Remote access"', 'label={byApp ? "System notification" : "Browser notification"}'];
  const files = [...webFiles("src/settings", ".tsx"), ...webFiles("src/notify", ".tsx"), ...webFiles("src/phone/more", ".tsx")];
  for (const file of files) {
    for (const m of readWebFile(file).matchAll(/<Switch\b((?:[^>{]|\{(?:[^{}]|\{[^{}]*\})*\})*)\/?>/g)) {
      const props = m[1]!;
      if (own.some((o) => props.includes(o))) continue;
      assert.match(props, /\bbyDefault\b/, `${file}: ${props.trim().split("\n")[0]}`);
    }
  }
});

test("Start at sign-in and the daily update check say they are on by default", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, [h(General, {}), h(Updates, {})]));
  t.after(() => view.unmount());
  const hintOf = (label: string) => {
    const box = [...view.root.querySelectorAll("[role=switch]")].find((s) => s.closest("label")?.textContent?.includes(label));
    return box && document.getElementById(box.getAttribute("aria-describedby") ?? "")?.textContent;
  };
  await until(() => !!hintOf("Start Flockdeck when you sign in") && !!hintOf("Check once a day"));
  assert.match(hintOf("Start Flockdeck when you sign in")!, /On by default\.$/);
  assert.match(hintOf("Check once a day")!, /Nothing installs by itself\. On by default\.$/);
});
