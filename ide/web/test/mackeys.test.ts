// The Mac's own defaults for the Alt shortcuts, where Option types characters,
// and the editor's keys on both platforms.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { actionFor, type Key } from "../src/app/shortcuts.ts";
import { editorKeys } from "../src/editor/keys.ts";
import { changedOn, comboOf, defaultOf, editorKeyList, editorKeyOf, refused, shortcutList, shortcutsPatch, type Shortcut } from "../src/settings/model.ts";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { KeysSettings } from "../src/settings/General.tsx";
import { fakeDesk } from "./fakedesk.ts";
import { button, mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const press = (code: string, m: { alt?: boolean; ctrl?: boolean; meta?: boolean; shift?: boolean }): Key => ({
  code, key: "", altKey: !!m.alt, ctrlKey: !!m.ctrl, metaKey: !!m.meta, shiftKey: !!m.shift,
});

test("on a Mac no default is Option alone, and each is one the browser lets a page have", () => {
  for (const s of shortcutList) {
    const keys = defaultOf(s.id, true);
    assert.ok(!keys.startsWith("Alt+"), `${s.id} is ${keys}`);
    assert.equal(refused(s.id, keys, undefined, true), undefined, `${s.id} ${keys}`);
  }
  for (const s of shortcutList) assert.equal(refused(s.id, defaultOf(s.id, false), undefined, false), undefined, s.id);
});

test("on a Mac the tool windows, waiting sessions, rerun and Go to symbol answer to Cmd, from a terminal too", () => {
  const mac = (k: Key, focus: "editor" | "terminal" = "terminal") => actionFor(k, focus, true);
  const cases: [Key, unknown][] = [
    [press("Digit1", { meta: true, alt: true }), { type: "tool", tool: "files" }],
    [press("Digit5", { meta: true, alt: true }), { type: "tool", tool: "team" }],
    [press("Digit0", { meta: true, alt: true }), { type: "dock" }],
    [press("BracketRight", { meta: true, alt: true }), { type: "waiting", step: 1 }],
    [press("BracketLeft", { meta: true, alt: true }), { type: "waiting", step: -1 }],
    [press("F10", { meta: true }), { type: "rerun" }],
  ];
  for (const [k, want] of cases) assert.deepEqual(mac(k), want, k.code);
  assert.deepEqual(mac(press("KeyO", { meta: true, alt: true }), "editor"), { type: "commandBox", chip: "Symbols" });
  // Option alone types: ¡, ∆ and ˚ stay the editor's and the terminal's.
  for (const code of ["Digit1", "KeyJ", "KeyK", "F10"]) assert.equal(mac(press(code, { alt: true })), undefined, code);
  assert.equal(mac(press("KeyN", { alt: true, shift: true }), "editor"), undefined);
  // Ctrl in a terminal is a control character; no app shortcut takes it on a Mac.
  assert.equal(comboOf(press("KeyG", { ctrl: true }), true), undefined);
});

test("on Windows and Linux the Alt defaults stay, and Ctrl+Alt is refused as AltGr", () => {
  const pc = (k: Key) => actionFor(k, "terminal", false);
  assert.deepEqual(pc(press("Digit1", { alt: true })), { type: "tool", tool: "files" });
  assert.deepEqual(pc(press("KeyJ", { alt: true })), { type: "waiting", step: 1 });
  assert.deepEqual(pc(press("F10", { alt: true })), { type: "rerun" });
  assert.equal(comboOf(press("Digit1", { ctrl: true, alt: true }), false), undefined);
  assert.match(refused("files", "Mod+Alt+Digit1", undefined, false)!, /AltGr/);
  // Inside a file the editor's key wins, so the shortcut would not work there.
  assert.equal(refused("replace", "Mod+KeyB", undefined, false), "Go to definition, in the editor, uses that one.");
  // Cmd+Option+J opens Chrome's console, and K Firefox's.
  for (const combo of ["Mod+Alt+KeyJ", "Mod+Alt+KeyK", "Mod+Alt+KeyI", "Mod+Alt+Shift+BracketRight"]) {
    assert.equal(refused("waitingNext" as Shortcut, combo, undefined, true), "The browser uses that one.", combo);
  }
});

function editorWith(mac: boolean) {
  const ran: string[] = [];
  const cmd = (name: string) => () => (ran.push(name), true);
  const view = new EditorView({
    state: EditorState.create({ doc: "a a a", extensions: editorKeys({ nextOccurrence: cmd("next"), dropOccurrence: cmd("drop"), allOccurrences: cmd("all"), format: cmd("format"), quickFix: cmd("fix"), signatureHelp: cmd("signature"), rename: cmd("rename") }, mac) }),
    parent: window.document.body as unknown as HTMLElement,
  });
  const key = (code: string, m: { alt?: boolean; ctrl?: boolean; meta?: boolean; shift?: boolean }) => {
    const e = new window.KeyboardEvent("keydown", { code, key: "x", altKey: !!m.alt, ctrlKey: !!m.ctrl, metaKey: !!m.meta, shiftKey: !!m.shift, bubbles: true, cancelable: true });
    Object.defineProperty(e, "getModifierState", { value: () => false });
    view.contentDOM.dispatchEvent(e as unknown as Event);
  };
  return { ran, key, done: () => view.destroy() };
}

test("the editor's occurrence keys are Ctrl+G and its kin on a Mac, and Alt+G on Windows", () => {
  const mac = editorWith(true);
  mac.key("KeyG", { ctrl: true });
  mac.key("KeyG", { ctrl: true, shift: true });
  mac.key("KeyG", { ctrl: true, meta: true });
  mac.key("KeyJ", { alt: true }); // types a delta
  assert.deepEqual(mac.ran, ["next", "drop", "all"]);
  mac.done();
  const pc = editorWith(false);
  pc.key("KeyG", { alt: true });
  pc.key("KeyJ", { alt: true });
  pc.key("KeyG", { ctrl: true });
  assert.deepEqual(pc.ran, ["next"]);
  pc.done();
});

test("Reformat is Ctrl+Shift+L on a Mac, where Cmd+Option+L is Chrome's Downloads, and Ctrl+Alt+L elsewhere", () => {
  const mac = editorWith(true);
  mac.key("KeyL", { meta: true, alt: true });
  mac.key("KeyL", { ctrl: true, shift: true });
  assert.deepEqual(mac.ran, ["format"]);
  mac.done();
  const pc = editorWith(false);
  pc.key("KeyL", { ctrl: true, alt: true });
  assert.deepEqual(pc.ran, ["format"]);
  pc.done();
});

test("no editor key on a Mac is Option with a key that types a character", () => {
  for (const k of editorKeyList) assert.ok(!/^Alt\+(Shift\+)?(Key|Digit|Minus|Equal|Bracket|Period)/.test(editorKeyOf(k, true)), `${k.id} is ${editorKeyOf(k, true)}`);
});

test("quick fixes are Alt+Enter, and on a Mac Ctrl+Enter or Option+Enter, not Chrome's Stop; the signature is Ctrl or Cmd+Shift+Space", () => {
  const mac = editorWith(true);
  mac.key("Period", { meta: true }); // Stop in Chrome
  mac.key("Enter", { ctrl: true });
  mac.key("Enter", { alt: true });
  mac.key("Space", { meta: true, shift: true });
  mac.key("F6", { shift: true });
  assert.deepEqual(mac.ran, ["fix", "fix", "signature", "rename"]);
  mac.done();
  const pc = editorWith(false);
  pc.key("Enter", { alt: true });
  pc.key("Period", { ctrl: true });
  pc.key("Space", { ctrl: true, shift: true });
  assert.deepEqual(pc.ran, ["fix", "signature"]);
  pc.done();
});

test("each platform reads and writes only its own changed shortcuts", () => {
  const settings = { shortcuts: { files: "Alt+Digit9" }, macShortcuts: { files: "Mod+Alt+Digit8" } };
  assert.deepEqual(changedOn(settings, true), { files: "Mod+Alt+Digit8" });
  assert.deepEqual(changedOn(settings, false), { files: "Alt+Digit9" });
  assert.deepEqual(shortcutsPatch({}, true), { macShortcuts: {} });
  assert.deepEqual(shortcutsPatch({}, false), { shortcuts: {} });
  assert.deepEqual(actionFor(press("Digit8", { meta: true, alt: true }), "other", true, changedOn(settings, true)), { type: "tool", tool: "files" });
  assert.deepEqual(actionFor(press("Digit9", { alt: true }), "other", false, changedOn(settings, false)), { type: "tool", tool: "files" });
  // The other platform's change does not reach this one.
  assert.equal(actionFor(press("Digit9", { alt: true }), "other", true, changedOn(settings, true)), undefined);
});

for (const [platform, mac] of [["Win32", false], ["MacIntel", true]] as const) {
  test(`Settings shows and restores the keys of the platform it runs on (${platform})`, { timeout: 20000 }, async (t) => {
    const was = Object.getOwnPropertyDescriptor(globalThis.navigator, "platform");
    Object.defineProperty(globalThis.navigator, "platform", { value: platform, configurable: true });
    t.after(() => (was ? Object.defineProperty(globalThis.navigator, "platform", was) : delete (globalThis.navigator as { platform?: string }).platform));
    const { host, app, done } = await fakeDesk();
    t.after(done);
    await settled(() => app.saveSettings({ shortcuts: { files: "Alt+Digit9" }, macShortcuts: { files: "Mod+Alt+Digit8" } }));
    const view = await mount(h(App.Provider, { value: app }, h(KeysSettings, {})));
    t.after(() => view.unmount());
    const text = () => view.root.textContent ?? "";
    assert.match(text(), mac ? /JetBrains-style keys, as on a Mac\. Windows and Linux keep their own\./ : /JetBrains-style keys, as on Windows and Linux\. A Mac keeps its own\./);
    assert.match(text(), mac ? /FilesCmd\+Alt\+8/ : /FilesAlt\+9/);
    await settled(() => button(view.root, "Restore default keys").click());
    await until(() => Object.keys(changedOn(host.settings, mac)).length === 0);
    assert.deepEqual(changedOn(host.settings, !mac), mac ? { files: "Alt+Digit9" } : { files: "Mod+Alt+Digit8" });
  });
}
