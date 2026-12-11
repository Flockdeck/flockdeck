// The Mac's own defaults for the Alt shortcuts, where Option types characters,
// and the editor's keys on both platforms.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";
import { actionFor, type Key } from "../src/app/shortcuts.ts";
import { editorKeys } from "../src/editor/keys.ts";
import { comboOf, defaultOf, refused, shortcutList, type Shortcut } from "../src/settings/model.ts";
import { window } from "./dom.ts";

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
  // Cmd+Option+J opens Chrome's console, and K Firefox's.
  for (const combo of ["Mod+Alt+KeyJ", "Mod+Alt+KeyK", "Mod+Alt+KeyI", "Mod+Alt+Shift+BracketRight"]) {
    assert.equal(refused("waitingNext" as Shortcut, combo, undefined, true), "The browser uses that one.", combo);
  }
});

function editorWith(mac: boolean) {
  const ran: string[] = [];
  const cmd = (name: string) => () => (ran.push(name), true);
  const view = new EditorView({
    state: EditorState.create({ doc: "a a a", extensions: editorKeys({ nextOccurrence: cmd("next"), dropOccurrence: cmd("drop"), allOccurrences: cmd("all") }, mac) }),
    parent: window.document.body as unknown as HTMLElement,
  });
  const key = (code: string, m: { alt?: boolean; ctrl?: boolean; meta?: boolean; shift?: boolean }) => {
    const e = new window.KeyboardEvent("keydown", { code, key: "x", altKey: !!m.alt, ctrlKey: !!m.ctrl, metaKey: !!m.meta, shiftKey: !!m.shift, bubbles: true, cancelable: true });
    Object.defineProperty(e, "getModifierState", { value: () => false });
    view.contentDOM.dispatchEvent(e as unknown as Event);
  };
  return { ran, key, done: () => view.destroy() };
}

test("the editor's occurrence keys are Ctrl+G and its kin on a Mac, and Alt+J on Windows", () => {
  const mac = editorWith(true);
  mac.key("KeyG", { ctrl: true });
  mac.key("KeyG", { ctrl: true, shift: true });
  mac.key("KeyG", { ctrl: true, meta: true });
  mac.key("KeyJ", { alt: true }); // types a delta
  assert.deepEqual(mac.ran, ["next", "drop", "all"]);
  mac.done();
  const pc = editorWith(false);
  pc.key("KeyJ", { alt: true });
  pc.key("KeyG", { ctrl: true });
  assert.deepEqual(pc.ran, ["next"]);
  pc.done();
});
