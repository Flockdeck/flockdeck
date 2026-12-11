// Which matches of a replace preview are replaced, and the shape of one change on a line.
import type { ReplaceMatch, ReplacePick, ReplacePreview } from "../../../proto/ts/proto.ts";

/** One change on a line: the text around it, what goes and what comes. */
export type LineChange = Pick<ReplaceMatch, "line" | "before" | "text" | "with" | "after">;

/** The matches the user took out, as "path#index". All others are picked. */
export type Unpicked = ReadonlySet<string>;

/** The files of a preview open in an editor with unsaved edits. */
export const unsavedIn = (p: ReplacePreview, dirty: (path: string) => boolean): Set<string> => new Set(p.files.filter((f) => dirty(f.path)).map((f) => f.path));

/** What to ask the host to replace: the picked matches of each file, leaving out files with unsaved edits and files with none picked. */
export function picksOf(p: ReplacePreview, unpicked: Unpicked, unsaved: ReadonlySet<string>): ReplacePick[] {
  // not shown: an id
  return p.files
    .filter((f) => !unsaved.has(f.path))
    .map((f) => ({ path: f.path, version: f.version, matches: f.matches.flatMap((_, i) => (unpicked.has(`${f.path}#${i}`) ? [] : [i])) }))
    .filter((f) => f.matches.length > 0);
}
