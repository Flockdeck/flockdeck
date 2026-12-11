// A file as a branch or commit has it, beside the working copy.
import { MaxFileSize, type FolderEntry, type FolderState } from "../../../proto/ts/proto.ts";
import { tabId, type Tab } from "../app/layout.ts";
import type { Transport } from "../net/transport.ts";
import { readAll } from "../net/transport.ts";
import { HostError } from "../net/transport.ts";
import { asText, type FileRef } from "../files/buffers.ts";
import { baseOf } from "../files/ops.ts";
import { shortId } from "../gitlog/model.ts";
import { visible } from "../app/text.ts";

/** One side of a comparison. */
export type Side = { kind: "text"; text: string } | { kind: "missing" } | { kind: "binary" };

/** The file at a ref: its side, the commit the ref named, and the file's name there. */
export interface AtRef {
  side: Side;
  commit: string;
  path: string;
}

const textSide = (bytes: Uint8Array): Side => {
  const text = asText(bytes);
  return text === undefined ? { kind: "binary" } : { kind: "text", text };
};

export async function readAtRef(transport: Transport, file: FileRef, ref: string): Promise<AtRef> {
  const r = await transport.call("vcs.fileAt", { ...file, ref });
  const side: Side = r.missing || r.stream === undefined ? { kind: "missing" } : textSide(await readAll(transport.stream(r.stream)));
  return { side, commit: r.commit, path: r.path };
}

/** The file on disk. */
export async function readWorking(transport: Transport, file: FileRef): Promise<Side> {
  try {
    const r = await transport.call("files.read", file);
    return textSide(await readAll(transport.stream(r.stream), r.size));
  } catch (e) {
    if (e instanceof HostError && e.code === "not_found") return { kind: "missing" };
    throw e;
  }
}

/** A branch by its name, a commit by its short id. */
export const refLabel = (ref: string) => (/^[0-9a-f]{40,64}$/.test(ref) ? `commit ${shortId(ref)}` : visible(ref));

/** What to show: the two texts with notes on them, or only a note. */
export type Comparison = { kind: "texts"; left: string; right: string; notes: string[] } | { kind: "note"; note: string };

/** How the file at a ref and the working copy compare. path is the file's name now. */
export function compare(path: string, ref: string, at: AtRef, working: Side): Comparison {
  const name = baseOf(path);
  const where = refLabel(ref);
  const left = at.side;
  if (left.kind === "missing" && working.kind === "missing") return { kind: "note", note: `Neither ${where} nor the working copy has ${name}.` };
  if (left.kind === "binary" || working.kind === "binary") {
    const on = left.kind === "binary" && working.kind === "binary" ? "on both sides" : left.kind === "binary" ? `on ${where}` : "in the working copy";
    return { kind: "note", note: `${name} is binary ${on}, so it cannot be compared as text.` };
  }
  const notes: string[] = [];
  if (left.kind === "missing") notes.push(`${where} has no ${name}.`);
  if (working.kind === "missing") notes.push(`The working copy has no ${name}.`);
  if (left.kind === "text" && at.path !== path) notes.push(`On ${where} it is ${at.path}.`);
  const a = left.kind === "text" ? left.text : "";
  const b = working.kind === "text" ? working.text : "";
  if (a === b) notes.push("No differences.");
  return { kind: "texts", left: a, right: b, notes };
}

/** Two sides of a comparison and what each is called. */
export interface Named {
  name: string;
  side: Side;
}

/** How two files, or a file and the clipboard's text, compare. */
export function compareTwo(left: Named, right: Named): Comparison {
  const sides = [left, right];
  const missing = sides.filter((s) => s.side.kind === "missing").map((s) => s.name);
  if (missing.length === 2) return { kind: "note", note: `Neither ${left.name} nor ${right.name} is there now.` };
  const binary = sides.filter((s) => s.side.kind === "binary").map((s) => s.name);
  if (binary.length > 0) return { kind: "note", note: `${binary.join(" and ")} ${binary.length > 1 ? "are" : "is"} not text, so they cannot be compared.` };
  const notes = missing.map((n) => `${n} is not there now.`);
  const a = left.side.kind === "text" ? left.side.text : "";
  const b = right.side.kind === "text" ? right.side.text : "";
  if (a === b) notes.push("No differences.");
  return { kind: "texts", left: a, right: b, notes };
}

// The clipboard's text of each comparison with it, by its tab's id. It is
// read when the comparison is asked for, since a page may read the clipboard
// only then, and is kept only while the window is open.
const clipboards = new Map<string, string>();

/** Keeps the clipboard's text for the comparison tab with id. */
export const keepClipboard = (id: string, text: string): void => void clipboards.set(id, text);

/** Lets go of the clipboard's text of the comparison tab with id, when it closes. */
export const dropClipboard = (id: string): void => void clipboards.delete(id);

/** The clipboard's text kept for the comparison tab with id. */
export const clipboardOf = (id: string): string | undefined => clipboards.get(id);

/** Opens a file beside the clipboard's text, read now. */
export async function compareWithClipboard(open: (t: Tab) => void, checkout: string, path: string, read = () => navigator.clipboard.readText()): Promise<void> {
  const tab: Tab = { kind: "compareFiles", path, checkout, with: "" };
  keepClipboard(tabId(tab), await readClipboard(read));
  open(tab);
}

/** Reads the clipboard's text for a comparison, refusing more than a file may hold. */
export async function readClipboard(read: () => Promise<string>): Promise<string> {
  let text: string;
  try {
    text = await read();
  } catch {
    throw new Error("The clipboard cannot be read here. Allow the page to read it, or paste into a new file and compare with that.");
  }
  if (new TextEncoder().encode(text).length > MaxFileSize) throw new Error(`The clipboard holds more than ${MaxFileSize >> 20} MB of text.`);
  return text;
}

/** The files of a folder comparison, by the folder each is in, folders in order. */
export function byFolder(entries: readonly FolderEntry[]): { dir: string; entries: FolderEntry[] }[] {
  const groups = new Map<string, FolderEntry[]>();
  for (const e of entries) {
    const dir = e.path.includes("/") ? e.path.slice(0, e.path.lastIndexOf("/")) : "";
    groups.set(dir, [...(groups.get(dir) ?? []), e]);
  }
  return [...groups].sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0)).map(([dir, entries]) => ({ dir, entries }));
}

/** How a folder comparison names each state. */
export const folderStateText: Record<FolderState, string> = {
  added: "Added",
  removed: "Removed",
  changed: "Changed",
  unchecked: "Same size, not compared",
};

/** What opening a file of a folder comparison shows: both files, or the one there is. */
export function folderEntryTab(tab: { checkout: string; path: string; with: string }, e: FolderEntry): Tab {
  const join = (dir: string) => (dir ? `${dir}/${e.path}` : e.path);
  const [left, right] = [join(tab.path), join(tab.with)];
  if (e.state === "added") return { kind: "file", path: right, checkout: tab.checkout };
  if (e.state === "removed") return { kind: "file", path: left, checkout: tab.checkout };
  return { kind: "compareFiles", path: left, with: right, checkout: tab.checkout };
}
