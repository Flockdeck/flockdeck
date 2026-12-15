// Text being written is kept on the device as it is typed. A phone browser
// may reload a page it put in the background, and the desktop window starts
// again with its host: what was half written must still be there after.
import { useEffect, useState } from "preact/hooks";
import type { Storage } from "./storage.ts";

/** Where the draft of one field on one machine is kept. */
export const draftKey = (machine: string, field: string) => `flockdeck.draft.${machine}.${field}`;

/** A store whose keys can be listed, as the browser's is. */
export interface ListedStorage {
  readonly length: number;
  key(index: number): string | null;
  removeItem(key: string): void;
}

/**
 * Removes every draft kept for machine: what was typed to a machine this
 * device no longer reaches is not left behind on it.
 */
export function forgetDrafts(storage: ListedStorage, machine: string): void {
  const prefix = draftKey(machine, "");
  const keys: string[] = [];
  for (let i = 0; i < storage.length; i++) {
    const k = storage.key(i);
    if (k?.startsWith(prefix)) keys.push(k);
  }
  for (const k of keys) storage.removeItem(k);
}

/** A field's text, read from storage at first and written back on each change; empty text is removed. */
export function useDraft(storage: Storage, key: string) {
  const [text, setText] = useState(() => storage.getItem(key) ?? "");
  useEffect(() => {
    if (text) storage.setItem(key, text);
    else storage.removeItem(key);
  }, [key, text]);
  return [text, setText] as const;
}
