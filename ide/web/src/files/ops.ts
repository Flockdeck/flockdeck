// Names for new and renamed files, checked before they are sent. The host
// checks again.
export const dirOf = (path: string) => path.slice(0, Math.max(0, path.lastIndexOf("/")));
export const baseOf = (path: string) => path.slice(path.lastIndexOf("/") + 1);
export const join = (dir: string, name: string) => (dir ? `${dir}/${name}` : name);

export function nameError(name: string, siblings: string[]): string | undefined {
  if (name === "") return "Enter a name";
  if (name === "." || name === "..") return "That name is not allowed";
  if (/[\\/\x00]/.test(name)) return "A name cannot contain / or \\";
  return siblings.includes(name) ? "That name is already used" : undefined;
}

/** Whether path is the one given or inside it. */
export const within = (path: string, parent: string) => path === parent || path.startsWith(parent + "/");

export type TreeMove = "next" | "previous" | "first" | "last" | "expand" | "collapse" | "parent" | "rename" | "delete";

/** What a key does on a row of the file tree, as in other trees. Enter opens, as a button does. */
export function treeKey(key: string, row: { dir: boolean; expanded: boolean }): TreeMove | undefined {
  switch (key) {
    case "ArrowDown":
      return "next";
    case "ArrowUp":
      return "previous";
    case "Home":
      return "first";
    case "End":
      return "last";
    case "ArrowRight":
      return !row.dir ? undefined : row.expanded ? "next" : "expand";
    case "ArrowLeft":
      return row.dir && row.expanded ? "collapse" : "parent";
    case "F2":
      return "rename";
    case "Delete":
      return "delete";
    default:
      return undefined;
  }
}

/** The open folders after one of them, or a folder above them, is renamed. */
export const renamedIn = (open: ReadonlySet<string>, from: string, to: string): Set<string> =>
  new Set([...open].map((p) => (p !== "" && within(p, from) ? to + p.slice(from.length) : p)));
