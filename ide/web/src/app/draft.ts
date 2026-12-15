// Text being written is kept on the device as it is typed. A phone browser
// may reload a page it put in the background, and the desktop window starts
// again with its host: what was half written must still be there after.
import { useEffect, useState } from "preact/hooks";
import type { Storage } from "./storage.ts";

/** Where the draft of one field on one machine is kept. */
export const draftKey = (machine: string, field: string) => `flockdeck.draft.${machine}.${field}`;

/** A field's text, read from storage at first and written back on each change; empty text is removed. */
export function useDraft(storage: Storage, key: string) {
  const [text, setText] = useState(() => storage.getItem(key) ?? "");
  useEffect(() => {
    if (text) storage.setItem(key, text);
    else storage.removeItem(key);
  }, [key, text]);
  return [text, setText] as const;
}
