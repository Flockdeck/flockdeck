import { test } from "node:test";
import { auditText } from "../src/settings/auditText.ts";
import assert from "node:assert/strict";
import { Controller } from "../src/app/controller.ts";
import { actionFor, type Key } from "../src/app/shortcuts.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { accountRows, clash, comboLabel, comboOf, quitText, rebind, refused, restartText, versionLine } from "../src/settings/model.ts";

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
  assert.equal(await app.saveSettings({ accent: "#3cc3b0" }), true);
  assert.equal(app.state.settings.accent, "#3cc3b0");
  const call = app.transport.call.bind(app.transport);
  app.transport.call = ((m: never, p: never) => (m === "settings.set" ? Promise.reject(new Error("disk full")) : call(m, p))) as typeof app.transport.call;
  assert.equal(await app.saveSettings({ accent: "#a58bff" }), false);
  assert.equal(app.state.settings.accent, "#3cc3b0");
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
    ["Account", "Not signed in"],
    ["Plan", "No plan"],
    ["Linked", "1 computer, 2 browsers"],
    ["Single sign-on", "Not set up on this relay"],
  ]);
  assert.deepEqual(accountRows({ ...state, account: undefined }), []);
});

test("the update screen says what a restart would lose", () => {
  const s = { current: "ide-v0.10.2", versions: [], available: true, latest: "ide-v0.11.0", checkedAt: "x", phase: "idle", working: 1, open: 5, local: true };
  assert.equal(versionLine(s), "0.10.2, 0.11.0 available");
  assert.equal(versionLine({ ...s, available: false }), "0.10.2, latest");
  assert.equal(restartText(s), "1 session is working. Its current turn will be lost. All conversations can be resumed afterwards.");
  assert.equal(restartText({ ...s, working: 0, open: 0 }), "No session is open.");
  assert.match(quitText(3), /^3 sessions are running/);
});

test("an audit line is words, not codes", () => {
  const devices = [{ id: "d2", name: "Phone" }] as unknown as Parameters<typeof auditText>[1];
  const entry = { time: "2026-12-05T10:00:00Z", deviceId: "d1", action: "verify", target: "d2", outcome: "ok" };
  assert.equal(auditText(entry, devices), "Verified Phone");
  assert.equal(auditText({ ...entry, action: "refused", outcome: "watch_role", count: 3 }, devices), "Refused Phone (watch role), 3 times");
});
