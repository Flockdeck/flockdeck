// A list of the files that differ between two states: a commit and its parent,
// or a branch and the working tree.
import type { ComponentChildren } from "preact";
import type { CommitFile } from "../../../proto/ts/proto.ts";
import { Placeholder } from "../controls/index.ts";
import { visible } from "../app/text.ts";

const statusWord: Record<string, string> = { A: "added", M: "changed", D: "deleted", R: "renamed", C: "copied", T: "type changed" };

/** What happened to f, in words. */
export const changeWord = (f: CommitFile) => (f.from ? `${statusWord[f.status]} from ${f.from}` : (statusWord[f.status] ?? f.status));

/** The files, each a button that shows it, with what else a row offers. */
export function ChangedFiles(p: { files: CommitFile[]; truncated?: boolean; none: string; show: (f: CommitFile) => void; actions?: (f: CommitFile) => ComponentChildren }) {
  return (
    <>
      {p.files.length === 0 && <Placeholder>{p.none}</Placeholder>}
      {p.files.map((f) => (
        <div class="change" key={f.path}>
          <div class="grow change-names">
            <button type="button" class="change-path" title={visible(f.path)} aria-label={`Show diff of ${visible(f.path)}`} onClick={() => p.show(f)}>
              {visible(f.path)}
            </button>
            <span class="list-line">{changeWord(f)}</span>
          </div>
          {p.actions?.(f)}
        </div>
      ))}
      {p.truncated && <Placeholder>More files changed than are listed.</Placeholder>}
    </>
  );
}
