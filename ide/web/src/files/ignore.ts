// Ignoring a file or folder through the checkout's own .gitignore: one line,
// anchored at the checkout and matching only that path, added to the end.
import { HostError, type Transport } from "../net/transport.ts";
import { eolOf } from "../app/text.ts";
import { fileKey, isDirty, type Buffers } from "./buffers.ts";

/**
 * The .gitignore line that matches path, and only it: anchored with a leading
 * slash, glob characters and a backslash escaped, trailing spaces kept, and a
 * folder ending in a slash. The slash also keeps a ! or # from starting it.
 */
export function ignoreLine(path: string, folder: boolean): string {
  // A line break would make two lines, the second matching anything.
  if (/[\r\n]/.test(path)) throw new Error("That name has a line break, so it cannot go in .gitignore.");
  // git status names an untracked folder with a slash at the end.
  if (path.endsWith("/")) [path, folder] = [path.slice(0, -1), true];
  let escaped = path.replace(/[\\*?[\]]/g, (c) => "\\" + c);
  // git drops trailing spaces from a line unless each is escaped.
  escaped = escaped.replace(/ +$/, (spaces) => spaces.replace(/ /g, "\\ "));
  return "/" + escaped + (folder ? "/" : "");
}

/** text with line added at the end, in text's own line ending, or undefined if it has it. */
export function withIgnored(text: string, line: string): string | undefined {
  const eol = eolOf(text);
  if (text.split(/\r?\n/).includes(line)) return undefined;
  const body = text === "" || text.endsWith("\n") ? text : text + eol;
  return body + line + eol;
}

/** What ignoring needs from the window. */
export interface IgnoreWindow {
  readonly transport: Pick<Transport, "call">;
  readonly buffers: Buffers;
  say(text: string): void;
  refreshStatus(): Promise<void>;
}

/** Ignores path, says what was done, and reads the status again. */
export async function ignore(w: IgnoreWindow, at: { projectId: string; checkout: string }, path: string, folder: boolean): Promise<void> {
  const line = ignoreLine(path, folder);
  const added = await ignorePath(w, at, path, folder);
  w.say(added ? `Added ${line} to .gitignore. A file git already tracks stays tracked.` : `.gitignore already has ${line}.`);
  await w.refreshStatus();
}

/**
 * Adds path to the .gitignore at the top of the checkout, making it if there
 * is none. It is saved as the editor saves, so local history keeps it before
 * and after. Unsaved changes to .gitignore are refused, not written over.
 * Returns false when the file already ignores path by that line.
 */
export async function ignorePath(w: IgnoreWindow, at: { projectId: string; checkout: string }, path: string, folder: boolean): Promise<boolean> {
  const ref = { ...at, path: ".gitignore" };
  const key = fileKey(ref);
  const held = w.buffers.get(key);
  if (held && isDirty(held)) throw new Error(".gitignore has unsaved changes. Save them first.");
  const line = ignoreLine(path, folder);
  await w.buffers.open(ref);
  const b = w.buffers.get(key)!;
  try {
    if (b.status === "error") {
      // No .gitignore yet.
      await w.transport.call("files.create", { ...ref, kind: "file", content: line + "\n" });
      return true;
    }
    if (b.status !== "ready") throw new Error(".gitignore is not a text file that can be added to.");
    const next = withIgnored(b.text, line);
    if (next === undefined) return false;
    w.buffers.edit(key, next);
    if (!(await w.buffers.save(key))) throw new HostError("conflict", w.buffers.get(key)?.saveError ?? ".gitignore changed on disk; try again.");
    return true;
  } finally {
    // A buffer read only for this is let go again.
    if (!held) w.buffers.forget(key);
  }
}
