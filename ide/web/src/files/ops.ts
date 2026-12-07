// Names for new and renamed files, checked before they are sent. The host
// checks again.
export const dirOf = (path: string) => path.slice(0, Math.max(0, path.lastIndexOf("/")));
export const baseOf = (path: string) => path.slice(path.lastIndexOf("/") + 1);
export const join = (dir: string, name: string) => (dir ? `${dir}/${name}` : name);

export function nameError(name: string, siblings: string[]): string | undefined {
  if (name === "") return "Type a name";
  if (name === "." || name === ".." || /[\\/\x00]/.test(name)) return "A name cannot contain / or \\";
  return siblings.includes(name) ? "That name exists" : undefined;
}

/** Whether path is the one given or inside it. */
export const within = (path: string, parent: string) => path === parent || path.startsWith(parent + "/");
