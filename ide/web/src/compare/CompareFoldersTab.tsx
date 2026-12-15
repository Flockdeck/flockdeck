// How one folder of a checkout differs from another, file by file. A file
// opens beside its namesake, or alone when only one folder has it. The list
// is one Tab stop: Up and Down move through the files, Enter opens one.
import { useCallback, useRef } from "preact/hooks";
import type { FolderEntry } from "../../../proto/ts/proto.ts";
import { Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { useOpen } from "../app/open.ts";
import { useRoving } from "../app/roving.ts";
import { listKeyDown } from "../app/arrows.ts";
import { plural, visible } from "../app/text.ts";
import { baseOf } from "../files/ops.ts";
import { byFolder, folderEntryTab, folderStateText } from "./model.ts";
import { onFilesChanged } from "./follow.ts";
import { ReadFailed } from "../app/ReadFailed.tsx";

export function CompareFoldersTab({ tab }: { tab: Extract<Tab, { kind: "compareFolders" }> }) {
  const app = useApp();
  const { projectId } = useAppPick("projectId");
  const diff = useLoad(
    () => app.transport.call("files.compareFolders", { projectId: projectId!, checkout: tab.checkout, path: tab.path, to: tab.with }),
    [tab.path, tab.with, tab.checkout],
    { follow: (again) => [onFilesChanged(app.transport, projectId, tab.checkout, again, [tab.path, tab.with])] },
  );
  const [left, right] = [tab.path || "the project", tab.with || "the project"];
  if (diff.error) return <ReadFailed load={diff} title="Cannot compare the folders" />;
  if (!diff.value) return <Loading text="Comparing..." load={diff} />;
  const { entries, skipped, truncated } = diff.value;
  return (
    <div class="file-tab compare-folders">
      <p class="muted compare-notes">
        {visible(right)} against {visible(left)}: {entries.length === 0 ? "no files differ" : truncated ? "more files differ than are listed" : entries.length === 1 ? "1 file differs" : `${entries.length} files differ`}.
        {skipped ? ` ${plural(skipped, "link or special file", "links or special files")} left out.` : ""}
        {truncated ? ` Only the first ${entries.length} are listed.` : ""}
      </p>
      {entries.length === 0 && <Placeholder>The folders hold the same files.</Placeholder>}
      <FolderList tab={tab} entries={entries} />
    </div>
  );
}

/** The files that differ, by folder. It mounts with the comparison, so the roving hook finds its list. */
function FolderList({ tab, entries }: { tab: Extract<Tab, { kind: "compareFolders" }>; entries: FolderEntry[] }) {
  const open = useOpen();
  const box = useRef<HTMLUListElement>(null);
  useRoving(box, ".compare-entry");
  const keyDown = useCallback((e: KeyboardEvent) => listKeyDown(e, box.current, ".compare-entry"), []);
  return (
    <ul class="diff-rows compare-folder-list" aria-label="Files that differ" ref={box}>
      {byFolder(entries).map((g) => (
        <li key={g.dir}>
          <span class="muted">{visible(g.dir || "/")}</span>
          <ul aria-label={visible(g.dir || "/")}>
            {g.entries.map((e) => (
              <li key={e.path} class={`compare-${e.state}`}>
                <button type="button" class="compare-entry" data-key={e.path} onClick={() => open(folderEntryTab(tab, e))} onKeyDown={keyDown}>
                  <span class="list-title">{visible(baseOf(e.path))}</span> <span class="muted">{folderStateText[e.state]}</span>
                </button>
              </li>
            ))}
          </ul>
        </li>
      ))}
    </ul>
  );
}
