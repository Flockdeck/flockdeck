// The merge card's key.

/** Ctrl+Enter, or Cmd+Enter on a Mac: on the Confirm merge page it opens the merge's confirmation, and in a box on it, sends the box. */
export const isMergeKey = (e: { key: string; ctrlKey: boolean; metaKey: boolean; altKey: boolean; shiftKey: boolean }, mac: boolean) =>
  e.key === "Enter" && !e.altKey && !e.shiftKey && (mac ? e.metaKey && !e.ctrlKey : e.ctrlKey && !e.metaKey);
