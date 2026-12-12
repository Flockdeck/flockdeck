// Which files of a branch's diff the user has marked viewed, on this device.
// A mark holds the file's blob ids, so it no longer counts once the agent
// changes that file again.
import { parseJSON, type Storage } from "../app/storage.ts";
import type { DiffFile } from "./model.ts";

/** The most marks kept for one checkout; the oldest go first. */
const maxMarks = 500;

/**
 * What a mark holds of the file: its blobs before and after, ids the diff
 * names in full, which no change to the file can keep. A file git wrote no
 * blobs for, a rename alone, has none until its text changes.
 */
const markOf = (f: DiffFile) => f.blobs;

export const viewedKey = (projectId: string, checkout: string) => `flockdeck.viewed.${projectId}:${checkout}`;

/** The marks kept for a checkout: each file's path and the blobs it was viewed at. */
export function readViewed(storage: Storage, key: string): Map<string, string> {
  const v = parseJSON(storage.getItem(key));
  const out = new Map<string, string>();
  if (Array.isArray(v)) for (const e of v) if (Array.isArray(e) && typeof e[0] === "string" && typeof e[1] === "string") out.set(e[0], e[1]);
  return out;
}

/**
 * Marks f viewed, or not, and keeps the marks. When the device's storage
 * refuses them, full, they hold for this page only, and saved is false.
 */
export function setViewed(storage: Storage, key: string, marks: Map<string, string>, f: DiffFile, viewed: boolean): { marks: Map<string, string>; saved: boolean } {
  const next = new Map(marks);
  next.delete(f.path);
  if (viewed) next.set(f.path, markOf(f));
  const kept = [...next].slice(-maxMarks);
  try {
    storage.setItem(key, JSON.stringify(kept));
    return { marks: new Map(kept), saved: true };
  } catch {
    return { marks: new Map(kept), saved: false };
  }
}

/** Drops a checkout's marks, as when its worktree is removed. */
export const forgetViewed = (storage: Storage, projectId: string, checkout: string) => storage.removeItem(viewedKey(projectId, checkout));

/** Whether f is viewed as it is now: marked, and not changed since. */
export const isViewed = (marks: Map<string, string>, f: DiffFile) => marks.get(f.path) === markOf(f);

/** Whether f was marked viewed and has changed since, so is to be read again. */
export const changedSinceViewed = (marks: Map<string, string>, f: DiffFile) => marks.has(f.path) && !isViewed(marks, f);

/** The diff's line of how many files are viewed, and how many changed since they were. */
export function viewedText(marks: Map<string, string>, files: readonly DiffFile[]): string {
  const viewed = files.filter((f) => isViewed(marks, f)).length;
  const changed = files.filter((f) => changedSinceViewed(marks, f)).length;
  return `${viewed} of ${files.length} files viewed` + (changed ? `, ${changed} changed since ${changed === 1 ? "it was" : "they were"}` : "");
}
