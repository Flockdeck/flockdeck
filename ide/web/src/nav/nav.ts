// Back and Forward, the files and places seen last, and bookmarks, for the
// open project. The lists are kept in the window's storage, by project; the
// trail Back follows lasts as long as the page.
import { createStore, type Store } from "../app/store.ts";
import type { Storage } from "../app/storage.ts";
import { emptyTrail, isMnemonic, jumped, maxBookmarks, maxPlaces, movedTo, parsePlaces, putFirst, sameFile, sameLine, step, toggled, withMnemonic, type FilePlace, type Place, type Trail } from "./places.ts";

export interface NavState {
  trail: Trail;
  /** The files seen last, newest first. */
  files: FilePlace[];
  /** The places the caret jumped from and to, newest first. */
  locations: Place[];
  bookmarks: Place[];
  /** What the last bookmark toggle did, for a screen reader: the mark beside the line is all a sighted person gets. */
  said: string;
}

/** What navigation needs from the window. */
export interface NavWindow {
  readonly storage: Storage;
  /** Where the caret is, in the file on screen. */
  here(): Place | undefined;
  /** Opens a place without counting it as a jump. */
  show(p: Place): void;
  say(text: string): void;
}

const keys = { files: "flockdeck.recentFiles.", locations: "flockdeck.recentPlaces.", bookmarks: "flockdeck.bookmarks." } as const;

const empty = (): NavState => ({ trail: emptyTrail(), files: [], locations: [], bookmarks: [], said: "" });

export class Nav {
  readonly store: Store<NavState> = createStore(empty());
  #w: NavWindow;
  #project: string | undefined;

  constructor(w: NavWindow) {
    this.#w = w;
  }

  /** Reads the lists of the project, which is now open. */
  enter(projectId: string | undefined): void {
    this.#project = projectId;
    if (!projectId) return this.store.set(empty());
    const read = (k: string) => this.#w.storage.getItem(k + projectId);
    this.store.set({
      trail: emptyTrail(),
      files: parsePlaces(read(keys.files), false, maxPlaces),
      locations: parsePlaces(read(keys.locations), true, maxPlaces),
      bookmarks: parsePlaces(read(keys.bookmarks), true, maxBookmarks),
      said: "",
    });
  }

  #set(patch: Partial<NavState>): void {
    this.store.set(patch);
    if (!this.#project) return;
    for (const k of ["files", "locations", "bookmarks"] as const) {
      if (patch[k]) this.#w.storage.setItem(keys[k] + this.#project, JSON.stringify(patch[k]));
    }
  }

  /**
   * A file is being opened, at a line or where it was: from the caret's place
   * that is a jump, unless it stays on the line.
   */
  opening(from: Place | undefined, to: FilePlace & { line?: number; col?: number }): void {
    const s = this.store.get();
    const patch: Partial<NavState> = {};
    const target: Place | undefined = to.line ? { checkout: to.checkout, path: to.path, line: to.line, col: to.col ?? 1 } : undefined;
    const stays = from && sameFile(from, to) && (!target || sameLine(from, target));
    if (from && !stays) {
      patch.trail = jumped(s.trail, from);
      patch.locations = putFirst(s.locations, from, sameLine);
    }
    if (target) patch.locations = putFirst(patch.locations ?? s.locations, target, sameLine);
    if (Object.keys(patch).length) this.#set(patch);
    this.visited(to);
  }

  /** A file is on screen. */
  visited(file: FilePlace): void {
    const files = this.store.get().files;
    if (files[0] && sameFile(files[0], file)) return;
    this.#set({ files: putFirst(files, { checkout: file.checkout, path: file.path }, sameFile) });
  }

  /** Goes back (-1) or forward (1) through the places jumped from. */
  go(dir: -1 | 1): void {
    const r = step(this.store.get().trail, this.#w.here(), dir);
    if (!r) return;
    this.store.set({ trail: r.trail });
    this.#w.show(r.to);
  }

  /** Puts a bookmark on the caret's line, or takes off the one there. */
  toggleBookmark(): void {
    const here = this.#w.here();
    if (!here) return this.#w.say("Put the caret on a line of a file to bookmark it.");
    const was = this.store.get().bookmarks;
    const bookmarks = toggled(was, here);
    this.#set({ bookmarks, said: bookmarks.length > was.length ? `Bookmarked line ${here.line}.` : `Deleted the bookmark on line ${here.line}.` });
  }

  /** The caret's line and the mnemonic of its bookmark, if it has one; undefined off a file. */
  mnemonicHere(): { place: Place; mnemonic: string | undefined } | undefined {
    const here = this.#w.here();
    return here && { place: here, mnemonic: this.store.get().bookmarks.find((m) => sameLine(m, here))?.mnemonic };
  }

  /**
   * Bookmarks a line with a mnemonic, a digit or letter, which another
   * bookmark that had it gives up; with none, its bookmark keeps none.
   */
  setMnemonic(p: Place, mnemonic: string | undefined): void {
    const m = mnemonic?.toUpperCase();
    if (m !== undefined && !isMnemonic(m)) throw new Error("A mnemonic is one digit or letter");
    this.#set({ bookmarks: withMnemonic(this.store.get().bookmarks, p, m), said: m ? `Bookmarked line ${p.line} as ${m}.` : `Bookmarked line ${p.line}.` });
  }

  removeBookmark(p: Place): void {
    this.#set({ bookmarks: this.store.get().bookmarks.filter((m) => !sameLine(m, p)) });
  }

  /** Edits moved a file's bookmarks to these lines. */
  moveBookmarks(file: FilePlace, lines: readonly number[]): void {
    this.#set({ bookmarks: movedTo(this.store.get().bookmarks, file, lines) });
  }

  clearBookmarks(): void {
    this.#set({ bookmarks: [] });
  }
}
