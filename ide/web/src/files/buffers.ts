// The text of every open file, and the rules that stop unsaved text being lost:
// a save names the version that was read, and a change on disk never replaces
// text the user has changed without being asked.
import { createStore, type Store } from "../app/store.ts";
import { HostError, readAll, writeAll, type Transport } from "../net/transport.ts";
import { utf8 } from "../net/frames.ts";
import { visible } from "../app/text.ts";
import { errorText } from "../app/errors.ts";
import { ordered } from "../app/latest.ts";

export interface FileRef {
  projectId: string;
  checkout: string;
  path: string;
}

interface Disk {
  /** undefined when the file was deleted. */
  text: string | undefined;
  version: string;
  /** Set when the file is there but cannot be shown, and says why. */
  why?: string;
  /** Where a deleted file went, when another path took its text: a rename. */
  movedTo?: string;
}

export interface Buffer {
  ref: FileRef;
  status: "loading" | "ready" | "binary" | "tooLarge" | "error";
  error?: string;
  /** What is in the editor. */
  text: string;
  /** What was last read from or written to disk. */
  saved: string;
  version: string;
  /** Set while the disk holds something the user has not chosen about. */
  disk?: Disk;
  saving: boolean;
  saveError?: string;
  /** Counts replacements of text from outside the editor. */
  revision: number;
  /** Set while a merge with the disk version has conflicts to resolve: the text before it. */
  merging?: { mine: string };
}

/** What a merge with the disk version calls each side in its conflict markers. */
export const diskMergeNames = { ours: "Your unsaved text", base: "As you opened it", theirs: "On disk" };

// not shown: an id
export const fileKey = (r: FileRef) => `${r.projectId}\n${r.checkout}\n${r.path}`;

/** A line of a file the window holds, trimmed, to show beside its place; "" for a file it does not hold. */
export const heldLine = (all: Record<string, Buffer>, ref: FileRef, line: number): string => all[fileKey(ref)]?.text.split("\n")[line - 1]?.trim() ?? "";
export const isDirty = (b: Buffer) => b.status === "ready" && b.text !== b.saved;

/** A checkout's files with unsaved edits, sorted, so that the same files make an equal list. */
export function unsavedPaths(all: Record<string, Buffer>, projectId: string | undefined, checkout: string): string[] {
  return Object.values(all)
    .filter((b) => b.ref.projectId === projectId && b.ref.checkout === checkout && isDirty(b))
    .map((b) => b.ref.path)
    .sort();
}

const params = (r: FileRef) => ({ projectId: r.projectId, checkout: r.checkout, path: r.path });

/** A file's bytes as text, or undefined when they are not UTF-8 text. */
export function asText(bytes: Uint8Array): string | undefined {
  if (bytes.includes(0)) return undefined;
  try {
    // ignoreBOM keeps a byte order mark, so saving does not strip it.
    return new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(bytes);
  } catch {
    return undefined;
  }
}

// same: the file is still at the version the window holds, and was not sent.
type Read = { kind: "text"; text: string; version: string } | { kind: "binary"; version: string } | { kind: "gone" } | { kind: "same" };

// How many paths changed with a deleted file are read to find where it went.
const maxRenameReads = 8;

export class Buffers {
  readonly store: Store<{ all: Record<string, Buffer> }> = createStore({ all: {} });
  #transport: Transport;
  /** The editors' own state for each file held, so undo survives switching tabs. */
  readonly editors = new Map<string, unknown>();

  /** A failed read or write as the person reads it. */
  #say: (e: unknown) => string;
  /** The files whose save was stopped by the connection going, to save once it is back. */
  #unsent = new Set<string>();

  constructor(transport: Transport, say: (e: unknown) => string = (e) => errorText(e, "the machine")) {
    this.#transport = transport;
    this.#say = say;
    // A save the lost connection stopped goes once it is back, over the version it was made on.
    transport.watchState((s) => {
      if (s.status !== "connected") return;
      const keys = [...this.#unsent];
      this.#unsent.clear();
      for (const key of keys) void this.save(key);
    });
  }

  get(key: string): Buffer | undefined {
    return this.store.get().all[key];
  }

  dirty(): Buffer[] {
    return Object.values(this.store.get().all).filter(isDirty);
  }

  #patch(key: string, patch: Partial<Buffer>): void {
    const b = this.get(key);
    if (b) this.store.set((s) => ({ all: { ...s.all, [key]: { ...b, ...patch } } }));
  }

  async #read(ref: FileRef, have?: string): Promise<Read> {
    try {
      const r = await this.#transport.call("files.read", { ...params(ref), ...(have ? { have } : {}) });
      if (r.same) return { kind: "same" };
      const text = asText(await readAll(this.#transport.stream(r.stream), r.size));
      return text === undefined ? { kind: "binary", version: r.version } : { kind: "text", version: r.version, text };
    } catch (e) {
      if (e instanceof HostError && e.code === "not_found") return { kind: "gone" };
      throw e;
    }
  }

  /** Reads a file that is not held yet. A held one is left as it is. */
  async open(ref: FileRef): Promise<void> {
    // A file opened again at a path is not the one that moved from it.
    this.#movedTo.delete(fileKey(ref));
    const key = fileKey(ref);
    const held = this.get(key);
    if (held && held.status !== "error") return;
    const blank: Buffer = { ref, status: "loading", text: "", saved: "", version: "", saving: false, revision: 0 };
    this.store.set((s) => ({ all: { ...s.all, [key]: blank } }));
    await this.#fill(key, ref);
  }

  // A file is read again while a read of it is on its way, after changes on
  // disk or a reconnect: a read the same as before is answered at once, one
  // with text once its text is through.
  readonly #reads = ordered<string>();

  // Reads a buffer that holds no text of the user's.
  async #fill(key: string, ref: FileRef): Promise<void> {
    const take = this.#reads.ask(key);
    try {
      const r = await this.#read(ref);
      if (!take()) return;
      // Text that replaces what an open tab showed counts as from outside.
      const was = this.get(key);
      const revision = (was?.revision ?? 0) + (was?.status === "loading" ? 0 : 1);
      if (r.kind === "text") this.#patch(key, { status: "ready", text: r.text, saved: r.text, version: r.version, revision });
      else if (r.kind === "binary") this.#patch(key, { status: "binary" });
      else this.#patch(key, { status: "error", error: `${visible(ref.path)} no longer exists` });
    } catch (e) {
      const err = e as HostError;
      if (!take()) return;
      this.#patch(key, err.code === "too_large" ? { status: "tooLarge" } : { status: "error", error: this.#say(err) });
    }
  }

  edit(key: string, text: string): void {
    if (this.get(key)?.status === "ready") this.#patch(key, { text });
  }

  /** Replaces the text from outside the editor, leaving it unsaved. */
  replace(key: string, text: string): void {
    const b = this.get(key);
    if (b?.status === "ready") this.#patch(key, { text, revision: b.revision + 1 });
  }

  // Where each file forgotten by a move went, for the editor still showing it.
  readonly #movedTo = new Map<string, string>();

  /** Forgets a file that moved to the file at key to: its editor's state, caret and undo go with it. */
  moved(key: string, to: string): void {
    const kept = this.editors.get(key);
    this.forget(key);
    if (kept) this.editors.set(to, kept);
    this.#movedTo.set(key, to);
  }

  /** Where the file at key moved to, asked once by the editor that showed it as it closes. */
  takeMove(key: string): string | undefined {
    const to = this.#movedTo.get(key);
    this.#movedTo.delete(key);
    return to;
  }

  forget(key: string): void {
    this.editors.delete(key);
    this.#reads.forget(key);
    this.store.set((s) => {
      const all = { ...s.all };
      delete all[key];
      return { all };
    });
  }

  /** Saves, unless the disk has moved. Returns whether the text is on disk. */
  async save(key: string): Promise<boolean> {
    const b = this.get(key);
    if (!b || b.status !== "ready" || b.saving || b.disk) return false;
    // The text has conflict markers in it until the merge is done.
    if (b.merging) return this.#patch(key, { saveError: "Finish the merge first: Done takes you back to the file." }), false;
    if (!isDirty(b)) return true;
    return this.#write(key, b.text, b.version);
  }

  async #write(key: string, text: string, expectedVersion: string): Promise<boolean> {
    const ref = this.get(key)!.ref;
    this.#patch(key, { saving: true, saveError: undefined });
    try {
      const body = utf8(text);
      const w = await this.#transport.call("files.write", { ...params(ref), expectedVersion, size: body.length });
      await writeAll(this.#transport.stream(w.stream), body);
      // The write does not return the new version, so read it back. If the
      // disk has moved again already, that is a change on disk like any other.
      const now = await this.#read(ref);
      if (now.kind === "text" && now.text === text) {
        this.#patch(key, { saved: text, version: now.version, disk: undefined, saving: false });
      } else {
        this.#patch(key, { saved: text, saving: false });
        await this.changedOnDisk(key);
      }
      return true;
    } catch (e) {
      const err = e as HostError;
      this.#patch(key, { saving: false });
      if (err.code === "unavailable" && this.#transport.state.status !== "connected") {
        this.#unsent.add(key);
        this.#patch(key, { saveError: "Not saved yet: the connection is lost. It is saved once it is back." });
        return false;
      }
      if (err.code === "conflict") await this.changedOnDisk(key);
      // A conflict that left nothing to choose about still has to be said.
      if (err.code !== "conflict" || !this.get(key)?.disk) this.#patch(key, { saveError: this.#say(err) });
      return false;
    }
  }

  /** Looks at the disk again after it may have changed. */
  async changedOnDisk(key: string): Promise<void> {
    const before = this.get(key);
    // A file shown as not text, too large or missing holds no edits, so it is
    // read again: it may have become one that can be edited.
    if (before && (before.status === "binary" || before.status === "tooLarge" || before.status === "error")) return this.#fill(key, before.ref);
    if (!before || before.status !== "ready" || before.saving) return;
    let r: Read;
    const take = this.#reads.ask(key);
    try {
      // A reconnect reads every open file again; one that has not changed is not sent.
      r = await this.#read(before.ref, before.version);
      if (!take()) return;
    } catch (e) {
      const err = e as HostError;
      if (!take()) return;
      // Other errors are not kept: the next change or save reports them.
      if (err.code !== "too_large" && err.code !== "invalid") return;
      const now = this.get(key);
      if (!now || now.saving) return;
      if (isDirty(now)) return this.#patch(key, { disk: { text: undefined, version: "", why: this.#say(err) } });
      return this.#patch(key, err.code === "too_large" ? { status: "tooLarge", disk: undefined } : { status: "error", error: this.#say(err), disk: undefined });
    }
    const b = this.get(key); // the user may have typed while it was read
    if (!b || b.saving) return;
    if (r.kind === "same") return b.version === before.version ? this.#patch(key, { disk: undefined }) : undefined;
    if (r.kind === "binary") {
      if (!isDirty(b)) return this.#patch(key, { status: "binary", disk: undefined });
      if (r.version === b.version) return this.#patch(key, { disk: undefined });
      return this.#patch(key, { disk: { text: undefined, version: r.version, why: "It is no longer a text file." } });
    }
    const text = r.kind === "text" ? r.text : undefined;
    const version = r.kind === "text" ? r.version : "";
    if (version === b.version) return this.#patch(key, { disk: undefined });
    if (text === b.text) return this.#patch(key, { saved: b.text, version, disk: undefined });
    if (!isDirty(b) && text !== undefined) {
      return this.#patch(key, { text, saved: text, version, disk: undefined, revision: b.revision + 1 });
    }
    if (text === b.saved) return this.#patch(key, { version, disk: undefined });
    this.#patch(key, { disk: { text, version } });
  }

  /**
   * Where the file at key went, if it was deleted on disk and one of paths,
   * changed about then, now has exactly the text it had on disk: a rename, as
   * an agent's shell does one. At most the first few paths are read.
   */
  async renamedTo(key: string, paths: readonly string[]): Promise<string | undefined> {
    const b = this.get(key);
    if (!b?.disk || b.disk.text !== undefined || b.disk.why || b.saved === "") return undefined;
    for (const path of paths.filter((x) => x !== b.ref.path).slice(0, maxRenameReads)) {
      if (this.get(fileKey({ ...b.ref, path }))) continue;
      const r = await this.#read({ ...b.ref, path }).catch(() => undefined);
      if (r?.kind === "text" && r.text === b.saved) return path;
    }
    return undefined;
  }

  /**
   * Merges the unsaved text with what is on disk, from the text as it was
   * read as the base. The disk version becomes the one a save goes over, and
   * the result stays unsaved, to be checked. Conflicts are marked as git
   * marks them, and merging is set until they are done. Returns how many
   * there are, "marked" when a text already has conflict markers, or
   * undefined when the texts cannot be merged.
   */
  async merge(key: string): Promise<number | "marked" | undefined> {
    // Loaded once asked for: most windows never merge.
    const { merge3 } = await import("./merge3.ts");
    const b = this.get(key);
    if (!b?.disk || b.disk.text === undefined || b.disk.why) return undefined;
    const r = merge3(b.saved, b.text, b.disk.text, diskMergeNames);
    if (r === undefined || r === "marked") return r;
    this.#patch(key, { text: r.text, saved: b.disk.text, version: b.disk.version, disk: undefined, revision: b.revision + 1, merging: r.conflicts ? { mine: b.text } : undefined });
    return r.conflicts;
  }

  /** Says where a deleted file with unsaved edits went, for its notice. */
  movedOnDisk(key: string, to: string): void {
    const b = this.get(key);
    if (b?.disk && b.disk.text === undefined && !b.disk.why) this.#patch(key, { disk: { ...b.disk, movedTo: to } });
  }

  /** Ends a merge: the text, with no markers left, goes back to the editor as it is. */
  doneMerging(key: string): void {
    if (this.get(key)?.merging) this.#patch(key, { merging: undefined, saveError: undefined });
  }

  /** Gives up a merge: the unsaved text is as it was, over the disk version. */
  cancelMerge(key: string): void {
    const b = this.get(key);
    if (b?.merging) this.#patch(key, { text: b.merging.mine, merging: undefined, revision: b.revision + 1, saveError: undefined });
  }

  /** Saves over exactly the disk version the user was shown. */
  async keepMine(key: string): Promise<boolean> {
    const b = this.get(key);
    // With no version of what is there, there is nothing to save over safely.
    if (!b?.disk || (b.disk.why && !b.disk.version)) return false;
    const { version } = b.disk;
    this.#patch(key, { disk: undefined, version });
    return this.#write(key, b.text, version);
  }

  /** Discards the user's text for what is on disk. */
  takeTheirs(key: string): void {
    const b = this.get(key);
    if (!b?.disk) return;
    const { text, version, why } = b.disk;
    if (why) {
      this.forget(key);
      return void this.open(b.ref);
    }
    if (text === undefined) return this.forget(key);
    this.#patch(key, { text, saved: text, version, disk: undefined, revision: b.revision + 1 });
  }

  /** The unsaved text of every changed file, for the clipboard. */
  unsavedText(): string {
    // not shown: the clipboard has the files' text as it is
    return this.dirty().map((b) => `==> ${b.ref.path} <==\n${b.text}`).join("\n\n");
  }
}

/** What is said when the folder shown is no longer on the disk; close: where the project can be closed. */
export const goneText = (folder: string, close = "from Projects"): string => `${visible(folder)} is not there any more. Put the folder back, or close the project ${close}.`;
