// Files renamed on disk, as an agent's shell does: an open file deleted lately
// whose text a path changed lately now has goes there with its tab. Loaded
// with the first change on disk, not with the first screen.
import { steady } from "../app/steady.ts";
import { fileKey, isDirty, type Buffers } from "./buffers.ts";

/** How long apart, in ms, a file's delete and its text's appearing elsewhere are taken as one rename. */
const renameWindow = 3000;

/** What following a rename needs of the window. */
export interface RenameWindow {
  readonly buffers: Buffers;
  readonly state: { readonly projectId?: string | undefined };
  /** Takes the tabs of path in checkout to `to`. */
  pathMoved(checkout: string, path: string, to?: string): void;
}

export class Renames {
  // Paths changed lately, with when, and when each open file was first seen
  // deleted: a rename may come as a delete and a create in two changes.
  #recent: { projectId: string; checkout: string; path: string; at: number }[] = [];
  readonly #goneAt = new Map<string, number>();
  readonly #w: RenameWindow;

  constructor(w: RenameWindow) {
    this.#w = w;
  }

  /**
   * Follows files renamed on disk after paths changed. With nothing unsaved a
   * file's tab goes where it went; with unsaved edits its notice says where,
   * to follow from there.
   */
  async follow(projectId: string, checkout: string, paths: string[]): Promise<void> {
    const { buffers } = this.#w;
    const now = steady();
    this.#recent = [...this.#recent.filter((r) => now - r.at <= renameWindow), ...paths.map((path) => ({ projectId, checkout, path, at: now }))];
    const candidates = [...new Set(this.#recent.filter((r) => r.projectId === projectId && r.checkout === checkout).map((r) => r.path))];
    for (const b of Object.values(buffers.store.get().all)) {
      const key = fileKey(b.ref);
      if (!b.disk || b.disk.text !== undefined || b.disk.why || b.disk.movedTo) {
        if (!b.disk) this.#goneAt.delete(key);
        continue;
      }
      if (b.ref.projectId !== projectId || b.ref.checkout !== checkout) continue;
      const gone = this.#goneAt.get(key) ?? now;
      this.#goneAt.set(key, gone);
      if (now - gone > renameWindow) continue;
      const to = await buffers.renamedTo(key, candidates);
      // A change after this one may have followed it meanwhile.
      const still = buffers.get(key);
      if (to === undefined || !still || this.#w.state.projectId !== projectId) continue;
      this.#goneAt.delete(key);
      if (isDirty(still)) buffers.movedOnDisk(key, to);
      else this.#w.pathMoved(checkout, b.ref.path, to);
    }
  }

  /** Takes a file's tab, with its unsaved edits, to where it was renamed on disk. */
  async followMove(key: string): Promise<void> {
    const { buffers } = this.#w;
    const b = buffers.get(key);
    const to = b?.disk?.movedTo;
    if (!b || to === undefined) return;
    const mine = b.text;
    this.#w.pathMoved(b.ref.checkout, b.ref.path, to);
    const ref = { ...b.ref, path: to };
    await buffers.open(ref);
    buffers.replace(fileKey(ref), mine);
  }
}
