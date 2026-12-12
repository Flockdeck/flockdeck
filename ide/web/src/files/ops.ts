// Names for new and renamed files, checked before they are sent. The host
// checks again.
export const dirOf = (path: string) => path.slice(0, Math.max(0, path.lastIndexOf("/")));
export const baseOf = (path: string) => path.slice(path.lastIndexOf("/") + 1);
export const join = (dir: string, name: string) => (dir ? `${dir}/${name}` : name);

/** The two letter tag a file row shows before the name of a script file. */
export const typeTag = (name: string) => (/\.[cm]?tsx?$/.test(name) ? "TS" : /\.([cm]?jsx?|json)$/.test(name) ? "JS" : "");

export function nameError(name: string, siblings: string[]): string | undefined {
  if (name === "") return "Enter a name";
  if (name === "." || name === "..") return "That name is not allowed";
  if (/[\\/\x00]/.test(name)) return "A name cannot contain / or \\";
  return siblings.includes(name) ? "That name is already used" : undefined;
}

/**
 * A folder typed as a path from the top of the checkout: "/" or nothing is
 * the top. The reason when it cannot be one.
 */
export function folderPath(text: string): { dir: string } | { error: string } {
  const dir = text.trim().replace(/^\/+|\/+$/g, "");
  if (dir === "") return { dir };
  if (dir.includes("\\")) return { error: "Use / between folders" };
  if (dir.split("/").some((part) => part === "" || part === "." || part === "..")) return { error: "That is not a folder in the project" };
  return { dir };
}

/** Whether path is the one given or inside it. */
export const within = (path: string, parent: string) => path === parent || path.startsWith(parent + "/");

/** The open folders after one of them, or a folder above them, is renamed. */
export const renamedIn = (open: ReadonlySet<string>, from: string, to: string): Set<string> =>
  new Set([...open].map((p) => (p !== "" && within(p, from) ? to + p.slice(from.length) : p)));

/**
 * The name a copy of name takes among taken: the name itself when it is free,
 * otherwise "a copy.txt", then "a copy 2.txt" and on. The extension stays
 * last, and a name that starts with a dot keeps it.
 */
export function copyName(name: string, taken: readonly string[], always = false): string {
  if (!always && !taken.includes(name)) return name;
  const dot = name.lastIndexOf(".");
  const [stem, ext] = dot > 0 ? [name.slice(0, dot), name.slice(dot)] : [name, ""];
  for (let n = 1; ; n++) {
    const next = `${stem} copy${n > 1 ? ` ${n}` : ""}${ext}`;
    if (!taken.includes(next)) return next;
  }
}

export type TreeCopyKey = "copy" | "paste" | "duplicate";

/** Ctrl+C, Ctrl+V and Ctrl+D on a row of the file tree, or Cmd on a Mac. */
export function treeCopyKey(e: Pick<KeyboardEvent, "key" | "ctrlKey" | "metaKey" | "altKey" | "shiftKey">, mac: boolean): TreeCopyKey | undefined {
  if ((mac ? !e.metaKey || e.ctrlKey : !e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return undefined;
  return ({ c: "copy", v: "paste", d: "duplicate" } as const)[e.key.toLowerCase() as "c" | "v" | "d"];
}

/** Where a row dragged from from may be dropped into the folder to: not where it is, nor inside itself. */
export const droppable = (from: string, to: string) => from !== "" && to !== dirOf(from) && !within(to, from);

/** A place in a file as Copy reference writes it: path:line, or path:first-last for several lines. */
export const reference = (path: string, start: number, end = start): string => (end > start ? `${path}:${start}-${end}` : `${path}:${start}`);
