// The other words people type for what an action's name says: "delete" for
// remove, "stop" for end. The command box finds an action by its name and by
// these.

const others: Record<string, string[]> = {
  remove: ["delete"],
  delete: ["remove"],
  end: ["stop", "kill", "quit", "terminate"],
  interrupt: ["stop", "cancel", "escape"],
  close: ["hide", "dismiss"],
  restart: ["reload", "rerun"],
  resume: ["continue"],
  reopen: ["restore", "undo"],
  settings: ["preferences", "options", "config"],
  terminal: ["shell", "console"],
  shell: ["terminal", "console"],
  new: ["start", "create", "open"],
  files: ["explorer", "tree", "sidebar"],
  shortcuts: ["hotkeys", "keybindings", "keymap"],
  export: ["download"],
  bookmark: ["mark", "favourite", "favorite"],
  bookmarks: ["marks", "favourites", "favorites"],
  problems: ["errors", "warnings", "diagnostics"],
  session: ["agent", "claude", "chat", "conversation"],
  sessions: ["agents"],
  find: ["search"],
  search: ["find"],
  needs: ["waiting", "attention"],
  changes: ["git", "diff", "commit"],
  commit: ["save", "checkin"],
  push: ["upload", "publish"],
  pull: ["update", "sync"],
  fetch: ["update", "sync"],
  stash: ["shelve"],
  undo: ["revert", "reset"],
  branches: ["checkout", "switch"],
  log: ["history"],
  show: ["toggle"],
  split: ["divide"],
  unsplit: ["join"],
  pin: ["stick"],
  queue: ["later"],
};

/**
 * What a setting is found by for query: its name, then those of its other
 * words that hold the query, as Settings' own search matches them.
 */
export function alsoWords(name: string, also: readonly string[] | undefined, query: string): string {
  const q = query.trim().toLowerCase();
  const hit = q ? (also ?? []).filter((w) => w.toLowerCase().includes(q)) : [];
  return hit.length > 0 ? `${name} ${hit.join(" ")}` : name;
}

/**
 * What an action is found by for query: its name, then those other words for
 * the words in it that a word of the query starts. Only those: the search
 * matches letters in order, so a name with every other word after it would
 * match queries that have nothing to do with it.
 */
export function findWords(name: string, query: string): string {
  const typed = query.toLowerCase().split(/[^a-z]+/).filter((w) => w.length > 1);
  const extra = [...new Set(name.toLowerCase().split(/[^a-z]+/).flatMap((w) => others[w] ?? []))].filter((o) => typed.some((w) => o.startsWith(w)));
  return extra.length > 0 ? `${name} ${extra.join(" ")}` : name;
}
