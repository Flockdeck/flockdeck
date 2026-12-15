// A settings page's Restore defaults: the host's settings the page shows, put
// back as they come. Each device's own (the layout, screen reader mode) stay.
import type { Settings, SettingsPatch } from "../../../proto/ts/proto.ts";
import { defaults } from "./defaults.ts";

/** Each page's host settings, as a patch back to their defaults. */
export const pageDefaults = {
  general: { accent: defaults.accent, history: defaults.history, memoryAsk: defaults.memoryAsk },
  editor: { editor: defaults.editor, todo: defaults.todo, debug: defaults.debug },
  terminal: { terminal: defaults.terminal },
} satisfies Record<string, SettingsPatch>;

const same = (a: unknown, b: unknown): boolean => {
  if (a === b) return true;
  if (typeof a !== "object" || typeof b !== "object" || a === null || b === null) return false;
  const ka = Object.keys(a), kb = Object.keys(b);
  return ka.length === kb.length && ka.every((k) => same((a as Record<string, unknown>)[k], (b as Record<string, unknown>)[k]));
};

/** Whether every setting the patch names already has the value it gives. */
export const atDefaults = (s: Settings, patch: SettingsPatch): boolean =>
  Object.entries(patch).every(([k, v]) => same(s[k as keyof Settings], v));

/** The settings as they are now, for the keys the patch names: what Undo puts back. */
export const before = (s: Settings, patch: SettingsPatch): SettingsPatch =>
  Object.fromEntries(Object.keys(patch).map((k) => [k, s[k as keyof Settings]]));
