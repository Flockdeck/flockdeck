// The page in the desktop app's window: what it tells the app for its tray,
// notifications and macOS menu, and the commands the app sends back.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { find, tabId } from "../src/app/layout.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { accelerator, commandEvent, desktopMessages, menuActions } from "../src/app/desktop.ts";
import { connectDesktop } from "../src/app/desktopBridge.ts";
import { appNotifier, readSettings } from "../src/notify/notify.ts";
import { leavingFor, openLink } from "../src/app/links.ts";
import { fileKey } from "../src/files/buffers.ts";

const settle = () => new Promise((r) => setTimeout(r, 30));

async function desktop(t: { after(f: () => unknown): void }, mac = false) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.txt": "one\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  const posted: string[] = [];
  app.notifier = appNotifier((m) => posted.push(m));
  const target = document.createElement("div");
  const stop = connectDesktop(app, (m) => posted.push(m), target, mac);
  t.after(() => (stop(), app.dispose()));
  await settle();
  const send = (detail: unknown) => target.dispatchEvent(new CustomEvent(commandEvent, { detail }));
  return { host, p, app, posted, send, stop };
}

test("a shortcut's keys are written as the desktop app's menu takes them", () => {
  for (const [combo, want] of [
    ["Mod+Shift+KeyF", "CmdOrCtrl+Shift+f"],
    ["Mod+Alt+BracketRight", "CmdOrCtrl+OptionOrAlt+]"],
    ["Mod+Shift+Digit7", "CmdOrCtrl+Shift+7"],
    ["Mod+F10", "CmdOrCtrl+F10"],
    ["Mod+Comma", "CmdOrCtrl+,"],
    ["Alt+Minus", "OptionOrAlt+-"],
    ["Ctrl+Shift+KeyL", "Ctrl+Shift+l"],
  ]) {
    assert.equal(accelerator(combo!), want, combo);
  }
  assert.equal(accelerator("Mod+Period"), undefined, "a key the menu has no name for is left off");
  // The menu follows the shortcuts as the settings change them.
  const search = (changed = {}) => menuActions(changed).find((a) => a.id === "commandBox");
  assert.deepEqual(search(), { id: "commandBox", label: "Search", menu: "go", accel: "CmdOrCtrl+p" });
  const menuOf = (id: string) => menuActions({}).find((a) => a.id === id)?.menu;
  assert.deepEqual([menuOf("settings"), menuOf("files"), menuOf("back")], ["app", "view", "go"]);
  assert.equal(search({ commandBox: "Mod+Shift+KeyK" })?.accel, "CmdOrCtrl+Shift+k");
  // Split right is in View, on Cmd+\.
  assert.deepEqual(menuActions({}).find((a) => a.id === "splitRight"), { id: "splitRight", label: "Split right", menu: "view", accel: "CmdOrCtrl+\\" });
});

test("the window tells the app its notification settings as they change, and that it is ready once it has its sessions", async (t) => {
  const { app, posted } = await desktop(t);
  // This controller was made outside the window, where they start off.
  assert.equal(posted[0], desktopMessages.notify + JSON.stringify({ notify: false, finished: false, helpers: true, names: false }));
  assert.ok(posted.includes(desktopMessages.ready));
  assert.ok(!posted.some((m) => m.startsWith(desktopMessages.menu)), "the menu is the Mac's only");
  posted.length = 0;
  app.setNotify({ browser: true, finished: true });
  assert.deepEqual(posted, [desktopMessages.notify + JSON.stringify({ notify: true, finished: true, helpers: true, names: false })]);
  app.setNotify({ browser: false, helpers: false });
  assert.equal(posted.at(-1), desktopMessages.notify + JSON.stringify({ notify: false, finished: true, helpers: false, names: false }));
  app.setNotify({ names: true });
  assert.equal(posted.at(-1), desktopMessages.notify + JSON.stringify({ notify: false, finished: true, helpers: false, names: true }));
  assert.equal(posted.filter((m) => m === desktopMessages.ready).length, 0, "ready is said once");
});

test("on a Mac the window sends the menu's actions with their keys", async (t) => {
  const { posted } = await desktop(t, true);
  const menu = posted.find((m) => m.startsWith(desktopMessages.menu));
  assert.ok(menu);
  const actions = JSON.parse(menu.slice(desktopMessages.menu.length)) as { id: string; accel?: string }[];
  assert.equal(actions.find((a) => a.id === "settings")?.accel, "CmdOrCtrl+,");
});

test("the app's commands open a session, Pair a device, Updates, Quit's question and a shortcut's action", async (t) => {
  const { host, p, app, send, stop } = await desktop(t);
  const s = host.addSession(p.id, "fix the tests");
  await settle();
  send({ kind: "session", id: s.id });
  assert.ok(find(app.state.layout, tabId({ kind: "session", sessionId: s.id })), "the session was not opened");
  send({ kind: "pair" });
  await settle();
  assert.equal(app.state.settingsPage, "devices", "Pair a device opens Devices");
  send({ kind: "updates" });
  assert.equal(app.state.settingsPage, "updates", "a release ready to install opens Updates");
  assert.equal(app.takeQuitAsk(), false, "and asks nothing");
  app.openSettings("devices");
  send({ kind: "quit" });
  assert.equal(app.state.settingsPage, "updates");
  assert.equal(app.takeQuitAsk(), true, "Quit's question is asked");
  assert.equal(app.takeQuitAsk(), false, "and asked once");
  send({ kind: "shortcut", id: "commandBox" });
  assert.equal(app.state.command?.chip, "Everything", "the shortcut's action was not done");
  app.store.set({ command: undefined });
  send({ kind: "shortcut", id: "nonsense" });
  assert.equal(app.state.command, undefined);
  send({ kind: "session" });
  stop();
  send({ kind: "pair" });
  assert.equal(app.state.settingsPage, "updates", "a command after it stopped did something");
});

test("Pair a device opens Remote and account while remote access is off, since a device cannot pair until it is on", async (t) => {
  const { host, app, send } = await desktop(t);
  host.remote = { ...host.remote, enabled: false, connected: false };
  send({ kind: "pair" });
  await settle();
  assert.equal(app.state.settingsPage, "remote");
  host.remote = { ...host.remote, enabled: true, connected: true };
  send({ kind: "pair" });
  await settle();
  assert.equal(app.state.settingsPage, "devices");
});

test("in the desktop app the page leaves notifications to the app, and Send test asks the app for one", async (t) => {
  assert.equal(readSettings(memoryStorage(), true).browser, true);
  assert.equal(readSettings(memoryStorage(), false).browser, false);
  const { host, p, app, posted } = await desktop(t);
  app.setNotify({ browser: true });
  const s = host.addSession(p.id, "work", { state: "working" });
  await settle();
  posted.length = 0;
  host.setSession(s.id, { state: "waiting" });
  await settle();
  assert.ok(!posted.includes(desktopMessages.notifyTest), "the page showed a notification as well as the app");
  assert.equal(app.notifier.show(), true);
  assert.deepEqual(posted, [desktopMessages.notifyTest]);
});

test("a link to another site goes to the browser, and a link within the page stays", () => {
  const origin = "http://127.0.0.1:4100";
  const link = (href: string) => {
    const a = document.createElement("a");
    a.href = href;
    a.innerHTML = "<span>docs</span>";
    return a.firstChild as Element;
  };
  assert.equal(leavingFor({ target: link("https://flockdeck.ai/docs"), button: 0 }, origin), "https://flockdeck.ai/docs");
  // The middle button opens a link too.
  assert.equal(leavingFor({ target: link("http://example.com/"), button: 1 }, origin), "http://example.com/");
  for (const href of [origin + "/?window=app", "#top", "mailto:a@example.com"]) {
    assert.equal(leavingFor({ target: link(href), button: 0 }, origin), undefined, href);
  }
  assert.equal(leavingFor({ target: link("https://flockdeck.ai/"), button: 2 }, origin), undefined);
  assert.equal(leavingFor({ target: document.createElement("div"), button: 0 }, origin), undefined);
});

test("in the desktop window a link is opened by the app, and in a browser tab by the browser", () => {
  const posted: string[] = [];
  openLink("https://flockdeck.ai/docs", (m) => posted.push(m));
  assert.deepEqual(posted, [desktopMessages.open + '"https://flockdeck.ai/docs"']);
  const opened: string[][] = [];
  openLink("https://flockdeck.ai/docs", undefined, (...a) => opened.push(a));
  assert.deepEqual(opened, [["https://flockdeck.ai/docs", "_blank", "noopener,noreferrer"]]);
});

test("a click on a link to another site asks the app to open it, and the window stays", async (t) => {
  const host = new FakeHost();
  const app = deskController(createClient(host.connect), memoryStorage());
  const posted: string[] = [];
  const target = document.createElement("div");
  const stop = connectDesktop(app, (m) => posted.push(m), target, false, "http://127.0.0.1:4100");
  t.after(() => (stop(), app.dispose()));
  target.innerHTML = `<a href="https://flockdeck.ai/docs" target="_blank">docs</a><a href="#here">here</a>`;
  const click = (a: Element) => {
    const e = new window.MouseEvent("click", { bubbles: true, cancelable: true, button: 0 });
    a.dispatchEvent(e);
    return e.defaultPrevented;
  };
  const [away, here] = [...target.querySelectorAll("a")];
  assert.equal(click(away!), true);
  assert.equal(click(here!), false);
  assert.deepEqual(
    posted.filter((m) => m.startsWith(desktopMessages.open)),
    [desktopMessages.open + '"https://flockdeck.ai/docs"'],
  );
});

test("the window tells the app when it has unsaved edits and when they are saved, so an update's restart waits for them", async (t) => {
  const { app, p, posted } = await desktop(t);
  const ref = { projectId: p.id, checkout: "", path: "a.txt" };
  await app.buffers.open(ref);
  const key = fileKey(ref);
  const said = () => posted.filter((m) => m.startsWith("flockdeck:unsaved:"));
  app.buffers.edit(key, "two\n");
  app.buffers.edit(key, "three\n");
  assert.deepEqual(said(), ["flockdeck:unsaved:true"], "said once, as it starts");
  assert.ok(await app.buffers.save(key));
  assert.deepEqual(said(), ["flockdeck:unsaved:true", "flockdeck:unsaved:false"]);
});
