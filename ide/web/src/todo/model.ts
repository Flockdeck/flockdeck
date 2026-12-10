// TODO items, as the host finds them, by file.
import type { SearchHit } from "../../../proto/ts/proto.ts";

/** The words typed in the setting, split at spaces and commas. */
export const todoWords = (text: string): string[] => text.split(/[\s,]+/).filter(Boolean);

export interface TodoFile {
  path: string;
  items: SearchHit[];
}

/** The items by file, files and lines in order. */
export function byFile(hits: readonly SearchHit[]): TodoFile[] {
  const files = new Map<string, SearchHit[]>();
  for (const h of hits) files.set(h.path, [...(files.get(h.path) ?? []), h]);
  return [...files]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([path, items]) => ({ path, items: items.sort((a, b) => a.line - b.line) }));
}
