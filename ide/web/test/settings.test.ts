import { test } from "node:test";
import assert from "node:assert/strict";
import { Controller } from "../src/app/controller.ts";
import { actionFor, type Key } from "../src/app/shortcuts.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import type { Session } from "../../proto/ts/proto.ts";
import { accountPage, accountRows, importedProjectsText, busyCounts, joinCode, clash, comboLabel, comboOf, billingElsewhere, openBilling, quitText, rebind, refused, restartText, restartTitle, updateFailedText, versionLine } from "../src/settings/model.ts";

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
  const app = new Controller(createClient(host.connect, { backoff: [0.01] }));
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
    account: { subscribed: false, desktops: 1, devices: 2 },
  };
  assert.deepEqual(accountRows(state), [
    // An empty account is drawn as the Sign in button alone.
    ["Account", ""],
    ["Plan", "No plan"],
    ["Single sign-on", "Not set up on this relay"],
    ["Linked", "1 computer, 2 browsers"],
  ]);
  assert.deepEqual(accountRows({ ...state, account: undefined }), []);
});

test("carried-over projects are counted in the note", () => {
  assert.match(importedProjectsText(1), /^1 project was brought over/);
  assert.match(importedProjectsText(3), /^3 projects were brought over/);
});

test("the update screen says what a restart would lose", () => {
  const s = { current: "ide-v0.10.2", versions: [], available: true, latest: "ide-v0.11.0", checkedAt: "x", phase: "idle", working: 1, open: 5, local: true };
  assert.equal(versionLine(s), "0.10.2, 0.11.0 available");
  assert.equal(versionLine({ ...s, available: false }), "0.10.2, latest");
  assert.match(quitText(3), /^3 sessions are running/);
});

test("the restart dialog names Flockdeck and counts busy sessions from the live list", () => {
  assert.equal(restartTitle("jim-pc"), "Restart Flockdeck on jim-pc?");
  assert.equal(restartTitle("jim-pc", "ide-v0.11.0"), "Update Flockdeck on jim-pc to 0.11.0 and restart?");
  const list = (...states: Session["state"][]) => states.map((state) => ({ state }) as Session);
  assert.deepEqual(busyCounts(list("working", "starting", "waiting", "idle", "exited")), { open: 4, working: 2, waiting: 1 });
  assert.equal(restartText(busyCounts(list("working", "idle"))), "1 session is working. Its current turn will be lost. All conversations can be resumed afterwards.");
  // A command approved at the desk runs while the session reads waiting; it is busy all the same.
  assert.equal(restartText(busyCounts(list("waiting"))), "1 session is waiting on you. Its current turn will be lost. All conversations can be resumed afterwards.");
  assert.equal(restartText(busyCounts(list("working", "working", "waiting"))),
    "2 sessions are working and 1 is waiting on you. Their current turns will be lost. All conversations can be resumed afterwards.");
  assert.equal(restartText(busyCounts(list("idle", "finished"))), "No session is busy. All conversations can be resumed afterwards.");
  assert.equal(restartText(busyCounts(list("exited"))), "No session is open.");
});

test("account and billing pages are the relay's, not the browser client's", () => {
  assert.equal(accountPage({ relay: "https://remote.example", clientOrigin: "https://app.example" } as never), "https://remote.example/");
  assert.equal(accountPage({ relay: "", clientOrigin: "" } as never), undefined);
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
    page: (url: string) => void seen.push(`page ${url}`),
  };
  const host = (answer: () => Promise<unknown>) => ({ call: (method: string, p: { open: boolean }) => (seen.push(`${method} open=${p.open}`), answer()) }) as never;
  const given = host(async () => ({ url: "https://billing.example/start" }));
  const refuse = (code: string) => host(() => Promise.reject(Object.assign(new Error("no"), { code })));
  const relay = "https://remote.example/";

  assert.equal(await openBilling(host(async () => ({ opened: true })), true, browser, relay), "Billing opened in your browser.");
  assert.deepEqual(seen.splice(0), ["remote.billingLink open=true"]);
  assert.equal(await openBilling(given, false, browser, relay), undefined);
  assert.deepEqual(seen.splice(0), ["remote.billingLink open=false", "tab https://billing.example/start opener=null"]);
  // A relay with no such link gets its own page, and the user is told why.
  assert.equal(await openBilling(refuse("not_found"), false, browser, relay), billingElsewhere);
  assert.deepEqual(seen.splice(0), ["remote.billingLink open=false", `tab ${relay} opener=null`]);
  assert.equal(await openBilling(refuse("not_found"), true, browser, relay), billingElsewhere);
  assert.deepEqual(seen.splice(0), ["remote.billingLink open=true", `page ${relay}`]);
  await assert.rejects(openBilling(refuse("unavailable"), false, browser, relay), /no/);
  assert.deepEqual(seen.splice(0), ["remote.billingLink open=false", "closed"]);
  // No tab: nothing is asked of the relay.
  await assert.rejects(openBilling(given, false, { ...browser, tab: () => null }, relay), /No new tab/);
  assert.deepEqual(seen, []);
});

test("set-remote's join code: the relay makes one, and this machine takes one only before it turns remote on", () => {
  const off = { enabled: false, connected: false, relay: "https://remote.example", clientOrigin: "c", local: true };
  // Nothing is registered, so there is no account to add a desktop to yet.
  assert.deepEqual(joinCode(off), { createReason: "Turn remote access on first", enter: true });
  const on = { ...off, enabled: true, connected: true, account: { subscribed: true, desktops: 1, devices: 1 } };
  assert.deepEqual(joinCode(on), { create: "https://remote.example/", enter: false });
  // From another device the switch cannot be turned on, so no code is asked for.
  assert.deepEqual(joinCode({ ...off, local: false }), { createReason: "Turn remote access on first", enter: false });
  // Registered but the relay could not be asked: its page may still work.
  assert.deepEqual(joinCode({ ...on, account: undefined, accountError: "relay down" }), { createReason: "The relay did not answer", enter: false });
});

test("a failed update reads as two sentences", () => {
  assert.equal(updateFailedText("the release list could not be reached"), "The release list could not be reached. Nothing was changed.");
  assert.equal(updateFailedText("The signature did not match."), "The signature did not match. Nothing was changed.");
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
