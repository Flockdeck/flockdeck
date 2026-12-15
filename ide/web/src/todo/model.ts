// The words the TODO view looks for, and which files it lists.

/** The words typed in the setting, split at spaces and commas. */
export const todoWords = (text: string): string[] => text.split(/[\s,]+/).filter(Boolean);

export type TodoScope = "project" | "file" | "changed";

/** The items whose text or file has every word of query, in any case; all of them for none. */
export function matching<T extends { path: string; text: string }>(items: T[], query: string): T[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  return words.length ? items.filter((h) => words.every((w) => h.text.toLowerCase().includes(w) || h.path.toLowerCase().includes(w))) : items;
}

export const todoScopes: { value: TodoScope; label: string }[] = [
  { value: "project", label: "Project" },
  { value: "file", label: "Current file" },
  { value: "changed", label: "Changed files" },
];

/** The items of the scope: all, those of the file on screen, or those of the files changed. */
export function inScope<T extends { path: string }>(items: T[], scope: TodoScope, file: string | undefined, changed: ReadonlySet<string>): T[] {
  if (scope === "file") return items.filter((h) => h.path === file);
  if (scope === "changed") return items.filter((h) => changed.has(h.path));
  return items;
}

/** What the view says when the scope has no items. */
export const noTodos = (scope: TodoScope): string =>
  scope === "file" ? "No TODO items in the current file" : scope === "changed" ? "No TODO items in the changed files" : "No TODO items";
