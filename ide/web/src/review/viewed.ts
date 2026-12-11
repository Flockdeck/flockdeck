// Which files of a branch's diff the user has marked viewed, on this device.
// A mark holds a fingerprint of the file's diff, so it no longer counts once
// the agent changes that file again.
import { parseJSON, type Storage } from "../app/storage.ts";
import type { DiffFile } from "./model.ts";

/** The most marks kept for one checkout; the oldest go first. */
const maxMarks = 500;

/** A short fingerprint of a file's diff: FNV-1a over its path and lines. */
export function fingerprint(f: DiffFile): string {
  let h = 0x811c9dc5;
  const add = (s: string) => {
    for (let i = 0; i < s.length; i++) {
      h ^= s.charCodeAt(i);
      h = Math.imul(h, 0x01000193);
    }
  };
  add(f.path);
  for (const l of f.lines) add(l ? `\n${l.sign}${l.text}` : "\n@");
  return (h >>> 0).toString(36) + "." + f.lines.length.toString(36);
}

export const viewedKey = (projectId: string, checkout: string) => `flockdeck.viewed.${projectId}:${checkout}`;

/** The marks kept for a checkout: each file's path and the fingerprint it was viewed at. */
export function readViewed(storage: Storage, key: string): Map<string, string> {
  const v = parseJSON(storage.getItem(key));
  const out = new Map<string, string>();
  if (Array.isArray(v)) for (const e of v) if (Array.isArray(e) && typeof e[0] === "string" && typeof e[1] === "string") out.set(e[0], e[1]);
  return out;
}

/** Marks f viewed, or not, and keeps the marks. */
export function setViewed(storage: Storage, key: string, marks: Map<string, string>, f: DiffFile, viewed: boolean): Map<string, string> {
  const next = new Map(marks);
  next.delete(f.path);
  if (viewed) next.set(f.path, fingerprint(f));
  const kept = [...next].slice(-maxMarks);
  storage.setItem(key, JSON.stringify(kept));
  return new Map(kept);
}

/** Whether f is viewed as it is now: marked, and not changed since. */
export const isViewed = (marks: Map<string, string>, f: DiffFile) => marks.get(f.path) === fingerprint(f);
