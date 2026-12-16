// Paths within a checkout, apart from the file operations (ops.ts), which the
// entry and the phone do not carry.

export const dirOf = (path: string) => path.slice(0, Math.max(0, path.lastIndexOf("/")));
export const baseOf = (path: string) => path.slice(path.lastIndexOf("/") + 1);
export const join = (dir: string, name: string) => (dir ? `${dir}/${name}` : name);

/** Whether path is the one given or inside it. */
export const within = (path: string, parent: string) => path === parent || path.startsWith(parent + "/");
