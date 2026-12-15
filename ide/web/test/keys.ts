// A key press as the shortcut table reads it, for tests of actionFor.
import type { Key } from "../src/app/shortcuts.ts";

/** The key at code with the modifiers in m held, and no character typed. */
export const press = (code: string, m: { alt?: boolean; ctrl?: boolean; meta?: boolean; shift?: boolean } = {}): Key => ({
  code, key: "", altKey: !!m.alt, ctrlKey: !!m.ctrl, metaKey: !!m.meta, shiftKey: !!m.shift,
});
