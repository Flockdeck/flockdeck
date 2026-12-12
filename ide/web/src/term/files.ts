// Which file of the project a path in a terminal names. A session's
// terminal looks in the session's checkout first, which in a folder of
// several repositories is its repository, then the checkout on screen, then
// the project folder. Only paths in a checkout's file list are files.
import type { Controller } from "../app/controller.ts";
import type { Transport } from "../net/transport.ts";
import type { PathFound } from "./links.ts";

// A file list is read again after this long, for files made since.
const fresh = 30_000;

/** The file lists of a project's checkouts, read when first asked for. */
export class FileNames {
  #lists = new Map<string, { at: number; names: Promise<Set<string>> }>();
  constructor(
    private readonly transport: Pick<Transport, "call">,
    private readonly now: () => number = Date.now,
  ) {}

  names(projectId: string, checkout: string): Promise<Set<string>> {
    const key = `${projectId}\n${checkout}`;
    const held = this.#lists.get(key);
    if (held && this.now() - held.at < fresh) return held.names;
    const names = this.transport.call("files.names", { projectId, checkout }).then((r) => new Set(r.paths));
    // A failed read is not kept, so the next one tries again.
    names.catch(() => this.#lists.delete(key));
    // A list past fresh is read again rather than used: those of checkouts
    // not asked about since, such as an ended session's worktree, go, or a
    // long day would keep every file list it read.
    for (const [k, l] of this.#lists) if (this.now() - l.at >= fresh) this.#lists.delete(k);
    this.#lists.set(key, { at: this.now(), names });
    return names;
  }

  /** How many checkouts' file lists are held. */
  get size(): number {
    return this.#lists.size;
  }
}

export interface FileAt {
  checkout: string;
  path: string;
}

/** A folder with forward slashes, and on Windows its drive letter in capitals, as paths are compared. */
const folder = (path: string) => path.replace(/\\/g, "/").replace(/^[a-z]:/, (d) => d.toUpperCase());

/**
 * The file a path names, in the first of the checkouts that has it. root is
 * the project folder, the checkout "" names; an absolute path, Windows ones
 * too, is read relative to the checkout it is in.
 */
export async function findFile(path: string, checkouts: string[], root: string, names: (checkout: string) => Promise<Set<string>>): Promise<FileAt | undefined> {
  for (const checkout of checkouts) {
    const base = folder(checkout || root).replace(/\/+$/, "");
    let rel = folder(path).replace(/^\.\//, "");
    if (rel.startsWith("/") || /^[A-Z]:\//.test(rel)) {
      if (!rel.startsWith(base + "/")) continue;
      rel = rel.slice(base.length + 1);
    }
    if (rel.startsWith("../")) continue;
    if ((await names(checkout)).has(rel)) return { checkout, path: rel };
  }
  return undefined;
}

const cached = new WeakMap<Controller, FileNames>();

/**
 * What opens a path in terminal id's output, if it is a file of the project:
 * in the editor, or where app.onOpenFile shows files, as the phone does.
 */
export function fileOpener(app: Controller, id: string): (p: PathFound) => Promise<(() => void) | undefined> {
  if (!cached.has(app)) cached.set(app, new FileNames(app.transport));
  const files = cached.get(app)!;
  return async (p) => {
    const projectId = app.state.projectId;
    const root = app.project?.root ?? "";
    if (!projectId || !root) return undefined;
    const session = app.state.sessions?.find((s) => s.termId === id && s.projectId === projectId);
    const own = session ? (session.checkout === root ? "" : session.checkout) : undefined;
    const checkouts = [...new Set([...(own !== undefined ? [own] : []), app.state.checkout, ""])];
    const at = await findFile(p.path, checkouts, root, (c) => files.names(projectId, c));
    if (!at) return undefined;
    const file = { checkout: at.checkout, path: at.path, ...(p.line && { line: p.line }), ...(p.col && { col: p.col }) };
    return () => (app.onOpenFile ? app.onOpenFile(file) : app.open({ kind: "file", ...file }));
  };
}
