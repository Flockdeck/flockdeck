// What a view reads of the files held open, redrawn only when its part changes:
// the whole store changes with every keystroke in any file.
import { useApp } from "../app/ctx.ts";
import { useSelect } from "../app/store.ts";
import { isDirty, type Buffer } from "./buffers.ts";

/** The buffer held under key, if any. */
export function useHeld(key: string): Buffer | undefined {
  return useSelect(useApp().buffers.store, (b) => b.all[key]);
}

/** The keys of the buffers with unsaved edits, matching which when given. */
export function useUnsaved(which: (b: Buffer) => boolean = () => true): string[] {
  return useSelect(useApp().buffers.store, (b) => Object.keys(b.all).filter((k) => isDirty(b.all[k]!) && which(b.all[k]!)));
}
