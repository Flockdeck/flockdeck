import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { General } from "../src/settings/General.tsx";
import { Help } from "../src/settings/Help.tsx";
import { ProjectSettings } from "../src/settings/ProjectSettings.tsx";
import { fakeDesk } from "./fakedesk.ts";
import { turnOnAtComputer } from "../src/devices/model.ts";
import { button, clipboard, isOff, mount, settled, until, window } from "./dom.ts";
import { deskController } from "./deskapp.ts";
import { actionFor, type Key } from "../src/app/shortcuts.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import type { Session } from "../../proto/ts/proto.ts";
import { accountRows, bindingOf, busyCounts, joinCode, clash, comboLabel, comboOf, billingElsewhere, billingTabs, openBilling, quitText, rebind, refused, shortcutList, restartText, restartTitle, updateFailedText, waitingText, versionLine, desktopState } from "../src/settings/model.ts";

const key = (code: string, mods: Partial<Key> = {}): Key => ({ code, key: code, altKey: false, ctrlKey: false, metaKey: false, shiftKey: false, ...mods });
const settle = () => new Promise((r) => setTimeout(r, 20));

test("combos are read by key code, with Cmd as Mod on a Mac", () => {
  assert.equal(comboOf(key("KeyP", { ctrlKey: true }), false), "Mod+KeyP");
  assert.equal(comboOf(key("KeyP", { metaKey: true }), true), "Mod+KeyP");
  assert.equal(comboOf(key("KeyP", { ctrlKey: true }), true), undefined);
  assert.equal(comboOf(key("KeyP"), false), undefined);
  assert.equal(comboOf(key("Escape", { altKey: true }), false), undefined);
  assert.equal(comboLabel("Mod+KeyP", false), "Ctrl P");
  assert.equal(comboLabel("Alt+Digit1", false), "Alt+1");
  assert.equal(comboLabel("Mod+Minus", false), "Ctrl+-");
  assert.equal(comboLabel("Mod+Shift+Equal", true), "Cmd+Shift+=");
});

test("browser and terminal keys are refused", () => {
  for (const c of ["Mod+KeyW", "Mod+KeyT", "Mod+Shift+KeyI", "Mod+KeyC", "Alt+F4"]) assert.ok(refused("commandBox", c), c);
  assert.ok(refused("dock", "Alt+KeyB"));
  assert.ok(refused("dock", "Mod+KeyE"), "a shortcut that works from a terminal needs Alt");
  assert.equal(refused("dock", "Alt+KeyN"), undefined);
  assert.equal(refused("commandBox", "Mod+KeyE"), undefined);
});

test("every default shortcut is one the user could choose, and no two share keys", () => {
  for (const s of shortcutList) assert.equal(refused(s.id, s.keys), undefined, s.id);
  assert.equal(new Set(shortcutList.map((s) => s.keys)).size, shortcutList.length);
  // Ctrl+H stays the browser's history.
  assert.ok(refused("replace", "Mod+KeyH"));
});

test("Ctrl+Shift+H opens Replace in files, but not from a terminal, where the keys go to the program", () => {
  const press = key("KeyH", { ctrlKey: true, shiftKey: true });
  assert.deepEqual(actionFor(press, "other", false), { type: "replace" });
  assert.deepEqual(actionFor(press, "editor", false), { type: "replace" });
  assert.equal(actionFor(press, "terminal", false), undefined);
  assert.equal(actionFor(press, "other", false, { replace: "Mod+Shift+KeyE" }), undefined);
});

test("Ctrl+, and Cmd+, open the settings, and a comma goes with Ctrl or Cmd alone", () => {
  assert.deepEqual(actionFor(key("Comma", { ctrlKey: true }), "editor", false), { type: "settings" });
  assert.deepEqual(actionFor(key("Comma", { metaKey: true }), "other", true), { type: "settings" });
  assert.equal(actionFor(key("Comma", { ctrlKey: true }), "terminal", false), undefined);
  assert.equal(comboLabel("Mod+Comma", true), "Cmd+,");
  assert.equal(refused("settings", "Mod+Comma"), undefined);
  assert.equal(refused("settings", "Alt+Comma", undefined, true), "A comma goes with Cmd alone.");
  assert.equal(refused("settings", "Mod+Shift+Comma", undefined, false), "A comma goes with Ctrl alone.");
});

test("a clash swaps, and a default is not stored", () => {
  assert.equal(clash("dock", "Alt+Digit2", {})?.id, "sessions");
  const next = rebind({}, "dock", "Alt+Digit2");
  assert.deepEqual(next, { dock: "Alt+Digit2", sessions: "Alt+Digit0" });
  assert.deepEqual(rebind(next, "dock", "Alt+Digit0"), {});
});

test("a changed shortcut is the one that acts", () => {
  const changed = { waitingNext: "Alt+KeyN" };
  const alt = (code: string) => key(code, { altKey: true });
  assert.deepEqual(actionFor(alt("KeyN"), "terminal", false, changed), { type: "waiting", step: 1 });
  assert.equal(actionFor(alt("KeyJ"), "terminal", false, changed), undefined);
  assert.equal(actionFor(key("KeyP", { ctrlKey: true }), "terminal", false, changed), undefined);
});

test("a setting that is not saved goes back, and one saved elsewhere arrives", async () => {
  const host = new FakeHost();
  const app = deskController(createClient(host.connect, { backoff: [0.01] }));
  await settle();
  assert.equal(await app.saveSettings({ accent: "#56c2a8" }), true);
  assert.equal(app.state.settings.accent, "#56c2a8");
  const call = app.transport.call.bind(app.transport);
  app.transport.call = ((m: never, p: never) => (m === "settings.set" ? Promise.reject(new Error("disk full")) : call(m, p))) as typeof app.transport.call;
  assert.equal(await app.saveSettings({ accent: "#b18cff" }), false);
  assert.equal(app.state.settings.accent, "#56c2a8");
  assert.equal(app.state.toast?.text, "disk full");
  host.emit("settings.changed", { ...app.state.settings, accent: "#5b83ff" });
  await settle();
  assert.equal(app.state.settings.accent, "#5b83ff");
  app.dispose();
  app.transport.close();
});

test("the account rows are the relay's words, and nothing when it has none", () => {
  const state = {
    enabled: true, connected: true, relay: "r", clientOrigin: "c", local: true,
    account: { subscribed: false, desktops: 1 },
  };
  assert.deepEqual(accountRows(state), [
    ["Account", "No email address"],
    ["Plan", "No plan"],
  ]);
  assert.deepEqual(accountRows({ ...state, account: undefined }), []);
});

test("the update screen says what a restart would lose", () => {
  const s = { current: "ide-v0.10.2", versions: [], available: true, latest: "ide-v0.11.0", checkedAt: "x", phase: "idle", working: 1, open: 5, local: true };
  assert.equal(versionLine(s), "0.10.2, 0.11.0 available");
  assert.equal(versionLine({ ...s, available: false }), "0.10.2, latest");
  assert.equal(quitText({ open: 3, working: 0, waiting: 0 }), "No session is busy. The sessions running now start again the next time Flockdeck starts.");
  assert.equal(
    quitText({ open: 3, working: 1, waiting: 0 }),
    "1 session is working. Its current turn will be lost. The sessions running now start again the next time Flockdeck starts.",
  );
  assert.equal(
    quitText({ open: 0, working: 0, waiting: 0 }, 2),
    "2 files have unsaved edits, which cannot be saved once Flockdeck quits. Cancel to save them first. No session is open.",
  );
  assert.match(quitText({ open: 0, working: 0, waiting: 0 }, 1), /^1 file has unsaved edits,/);
});

test("the restart dialog names Flockdeck and counts busy sessions from the live list", () => {
  assert.equal(restartTitle("jim-pc"), "Restart Flockdeck on jim-pc?");
  assert.equal(restartTitle("jim-pc", "ide-v0.11.0"), "Update Flockdeck on jim-pc to 0.11.0 and restart?");
  const list = (...states: Session["state"][]) => states.map((state) => ({ state }) as Session);
  assert.deepEqual(busyCounts(list("working", "starting", "waiting", "idle", "exited")), { open: 4, working: 2, waiting: 1 });
  assert.equal(restartText(busyCounts(list("working", "idle"))), "1 session is working. Its current turn will be lost. Open sessions start again once Flockdeck is back.");
  // A command approved at the desk runs while the session reads waiting; it is busy all the same.
  assert.equal(restartText(busyCounts(list("waiting"))), "1 session is waiting on you. Its current turn will be lost. Open sessions start again once Flockdeck is back.");
  assert.equal(restartText(busyCounts(list("working", "working", "waiting"))),
    "2 sessions are working and 1 is waiting on you. Their current turns will be lost. Open sessions start again once Flockdeck is back.");
  assert.equal(restartText(busyCounts(list("idle", "finished"))), "No session is busy. Open sessions start again once Flockdeck is back.");
  assert.equal(restartText(busyCounts(list("exited"))), "No session is open.");
});

test("Billing is opened by the host at its own computer, and in a tab that cannot reach back elsewhere", async () => {
  const seen: string[] = [];
  const browser = {
    tab: () => {
      const t = {
        opener: "app" as unknown,
        location: { replace: (url: string) => void seen.push(`tab ${url} opener=${t.opener}`) },
        close: () => void seen.push("closed"),
      };
      return t;
    },
  };
  const host = (answer: () => Promise<unknown>) => ({ call: (method: string, p: { open: boolean }) => (seen.push(`${method} open=${p.open}`), answer()) }) as never;
  const given = host(async () => ({ url: "https://billing.example/start" }));
  const refuse = (code: string) => host(() => Promise.reject(Object.assign(new Error("no"), { code })));

  assert.equal(await openBilling(host(async () => ({ opened: true })), true, browser), "Billing opened in your browser.");
  assert.deepEqual(seen.splice(0), ["remote.billingLink open=true"]);
  assert.equal(await openBilling(given, false, browser), undefined);
  assert.deepEqual(seen.splice(0), ["remote.billingLink open=false", "tab https://billing.example/start opener=null"]);
  // A relay with no such link is said to have none, and nothing is opened.
  assert.equal(billingElsewhere, "Billing is not available on this Flockdeck Remote service.");
  assert.equal(await openBilling(refuse("not_found"), false, browser), billingElsewhere);
  assert.deepEqual(seen.splice(0), ["remote.billingLink open=false", "closed"]);
  assert.equal(await openBilling(refuse("not_found"), true, browser), billingElsewhere);
  assert.deepEqual(seen.splice(0), ["remote.billingLink open=true"]);
  await assert.rejects(openBilling(refuse("unavailable"), false, browser), /no/);
  assert.deepEqual(seen.splice(0), ["remote.billingLink open=false", "closed"]);
  // No tab: nothing is asked of the relay.
  await assert.rejects(openBilling(given, false, { ...browser, tab: () => null }), /No new tab/);
  assert.deepEqual(seen, []);
});

test("Billing's tab opens blank, with a handle to send on, and reaches the billing page", async () => {
  const asked: unknown[][] = [];
  const sent: string[] = [];
  const win = {
    // As a browser does: noopener gives back no tab.
    open: (...args: unknown[]) => {
      asked.push(args);
      if (String(args[2] ?? "").includes("noopener")) return null;
      const t = { opener: "app" as unknown, location: { replace: (url: string) => void sent.push(`${url} opener=${t.opener}`) }, close: () => {} };
      return t;
    },
  };
  const host = { call: async () => ({ url: "https://billing.example/start" }) } as never;
  assert.equal(await openBilling(host, false, billingTabs(win)), undefined);
  assert.deepEqual(asked, [["", "_blank"]]);
  assert.deepEqual(sent, ["https://billing.example/start opener=null"]);
});

test("a join code is made here once this computer is on an account, and one is entered only before remote access is on", () => {
  const off = { enabled: false, connected: false, relay: "https://remote.example", clientOrigin: "c", local: true };
  assert.deepEqual(joinCode(off), { reason: "Turn remote access on first", enter: true });
  const on = { ...off, enabled: true, connected: true, account: { subscribed: true, desktops: 1 } };
  assert.deepEqual(joinCode(on), { enter: false });
  // From another device the switch cannot be turned on, so no code is asked for.
  assert.deepEqual(joinCode({ ...off, local: false }), { reason: "Turn remote access on first", enter: false });
  assert.deepEqual(joinCode({ ...on, account: undefined, accountError: "relay down" }), { reason: "The relay did not answer", enter: false });
  // A code adds a computer to the account, which is done at a computer on it.
  assert.deepEqual(joinCode({ ...on, local: false }), { reason: "Make a join code on a desktop on the account", enter: false });
});

test("a desktop says whether it is online, and when it was last seen", () => {
  const d = { id: "lab", name: "lab-02", online: false, self: false };
  assert.equal(desktopState({ ...d, online: true }), "Online");
  assert.equal(desktopState(d), "Not seen yet");
  assert.match(desktopState({ ...d, lastSeen: "2026-12-01T09:00:00Z" }), /^Last seen /);
});

test("a failed update says what failed, that nothing changed, and what to do next", () => {
  const next = "Nothing was changed, and this version keeps running. Try again later. If it fails again, the Flockdeck log, under Settings, Help and logs, says why.";
  assert.equal(updateFailedText("the release list could not be reached"), `The release list could not be reached. ${next}`);
  assert.equal(updateFailedText("The signature did not match."), `The signature did not match. ${next}`);
});

test("a restart put off until idle says when it comes, and what goes in with it", () => {
  assert.equal(waitingText("v1.0.30"), "Flockdeck restarts into 1.0.30 as soon as no session is working. Sessions waiting on you do not hold it up.");
  assert.equal(waitingText(undefined), "Flockdeck restarts as soon as no session is working. Sessions waiting on you do not hold it up.");
});

test("a swap that would give a terminal shortcut keys without Alt is refused", () => {
  // Search on Alt+1 would hand Files Ctrl+P, which a focused terminal would lose to it.
  assert.equal(refused("commandBox", "Alt+Digit1"), undefined);
  assert.match(refused("commandBox", "Alt+Digit1", {}) ?? "", /Files uses that one/);
  // Two Alt shortcuts still swap.
  assert.equal(refused("files", "Alt+Digit2", {}), undefined);
  assert.deepEqual(rebind({}, "files", "Alt+Digit2"), { files: "Alt+Digit2", sessions: "Alt+Digit1" });
  // Search taking an unused Alt combo is fine.
  assert.equal(refused("commandBox", "Alt+KeyX", {}), undefined);
});

test("a stored shortcut the browser or a terminal keeps is passed over for the default", () => {
  assert.equal(bindingOf("dock", { dock: "Mod+Minus" }), shortcutList.find((s) => s.id === "dock")!.keys);
  assert.equal(bindingOf("dock", { dock: "Mod+KeyV" }), shortcutList.find((s) => s.id === "dock")!.keys);
  assert.equal(bindingOf("back", { back: "Alt+Shift+Minus" }), "Alt+Shift+Minus");
  // A terminal action may have Cmd on a Mac, but needs Alt elsewhere.
  assert.equal(bindingOf("structure", { structure: "Mod+Shift+Digit7" }, true), "Mod+Shift+Digit7");
  assert.equal(bindingOf("structure", { structure: "Mod+Shift+Digit7" }, false), "Alt+Digit7");
  const minus: Key = { key: "-", code: "Minus", altKey: false, ctrlKey: true, metaKey: false, shiftKey: false };
  assert.equal(actionFor(minus, "other", false, { dock: "Mod+Minus" }), undefined);
});

test("Check this machine, in Help and logs, lists each check with what to do, and a watching device does not see it", async (t) => {
  const { host, app, done } = await fakeDesk();
  t.after(done);
  const view = await mount(h(App.Provider, { value: app }, h(Help, null)));
  t.after(() => view.unmount());
  const check = () => [...view.root.querySelectorAll("button")].find((b) => /^Check( again)?$/.test(b.textContent!));
  await until(() => check() !== undefined);
  assert.ok(view.root.querySelector(".doctor") === null, "nothing is checked until asked");
  // The log's last lines are folded, and read only once opened.
  const last = view.root.querySelector<HTMLDetailsElement>("details.log-last")!;
  assert.ok(!last.open && !host.calls.some((c) => c.method === "host.logs"));
  last.open = true;
  await settled(() => last.dispatchEvent(new window.Event("toggle") as unknown as Event));
  await until(() => host.calls.some((c) => c.method === "host.logs"));

  await settled(() => check()!.click());
  await until(() => view.root.querySelectorAll(".doctor li").length === 2);
  const lines = [...view.root.querySelectorAll(".doctor li")].map((li) => li.textContent);
  assert.deepEqual(lines, ["OKClaude Code: 2.1.300", "WarningDisk space: 3.0 GB freeFree some space on the drive that holds /home/me/.config/flockdeck-ide."]);
  assert.equal(check()!.textContent, "Check again");

  // A failed check says why, in place.
  host.failing.add("host.doctor");
  await settled(() => check()!.click());
  await until(() => /busy/.test(view.root.textContent!));

  host.role = "watch";
  const watcher = deskController(createClient(host.connect));
  t.after(() => watcher.dispose());
  await settled();
  const watched = await mount(h(App.Provider, { value: watcher }, h(Help, null)));
  t.after(() => watched.unmount());
  await settled();
  assert.ok(!/Check this machine/.test(watched.root.textContent!));
});

test("Start Flockdeck when you sign in is on by default, and only the host's computer turns it on", async (t) => {
  const { host, app, done } = await fakeDesk();
  t.after(done);
  const view = await mount(h(App.Provider, { value: app }, h(General, null)));
  t.after(() => view.unmount());
  const signIn = (root: HTMLElement) =>
    [...root.querySelectorAll<HTMLInputElement>('input[role="switch"]')].find((i) => i.parentElement!.textContent === "Start Flockdeck when you sign in");
  const toggle = () => signIn(view.root);
  await until(() => toggle() !== undefined);
  assert.equal(toggle()!.checked, true);

  // From another device it can be turned off, and not on again.
  host.local = false;
  await settled(() => toggle()!.click());
  await until(() => !host.autostart && toggle()?.checked === false);
  assert.ok(isOff(toggle()!));
  assert.equal(toggle()!.parentElement!.title, turnOnAtComputer);

  host.local = true;
  const again = await mount(h(App.Provider, { value: app }, h(General, null)));
  t.after(() => again.unmount());
  const there = () => signIn(again.root);
  await until(() => !!there() && !isOff(there()!));
  await settled(() => there()!.click());
  await until(() => host.autostart);
});


test("This project keeps the open project's model, helper question, format on save and Rerun on save on the host", async (t) => {
  const { host, app, p, done } = await fakeDesk();
  t.after(done);
  app.store.set({ projects: host.projects, projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(ProjectSettings, null)));
  t.after(() => view.unmount());
  const toggle = (label: string) => {
    const l = [...view.root.querySelectorAll("label")].find((x) => x.textContent?.includes(label))!;
    l.querySelector("input")!.click();
  };
  await settled(() => toggle("Reformat files"));
  await until(() => !!host.projects[0]!.formatOnSave);
  await settled(() => toggle("Run the latest tests again"));
  await until(() => !!host.projects[0]!.rerunOnSave);
  assert.equal(app.project?.rerunOnSave, true);
  await settled(() => toggle("Ask before a session starts a helper"));
  await until(() => host.calls.some((c) => c.method === "team.setSpawnAsk" && c.params.ask === false));
  app.store.set({ projectId: undefined });
  await settled();
  assert.match(view.root.textContent!, /Open a project to change its settings/);
});

test("Copy report copies the checks with the version for a bug report", async (t) => {
  const { app, done } = await fakeDesk();
  t.after(done);
  const written = clipboard(t, async () => "");
  const view = await mount(h(App.Provider, { value: app }, h(Help, null)));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Flockdeck fake on"));
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "Copy report"), "nothing to copy before a check");
  await settled(() => button(view.root, "Check").click());
  await until(() => !!view.root.querySelector(".doctor"));
  await settled(() => button(view.root, "Copy report").click());
  await until(() => written.length === 1);
  assert.equal(
    written[0],
    "Flockdeck fake, linux amd64\nOK: Claude Code: 2.1.300\nWarning: Disk space: 3.0 GB free. Free some space on the drive that holds /home/me/.config/flockdeck-ide.",
  );
  assert.match(view.root.textContent!, /Copied\. It names folders on this machine, so look it over before you share it\./);
});

test("Help says the log hides tokens and keys but still names projects and files", async (t) => {
  const { app, done } = await fakeDesk();
  t.after(done);
  const view = await mount(h(App.Provider, { value: app }, h(Help, null)));
  t.after(() => view.unmount());
  assert.match(view.root.textContent!, /Tokens and keys are hidden in it as it is written\. It still names your projects and files, so look it over before you share it\./);
});
