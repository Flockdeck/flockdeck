// How one folder of a checkout differs from another, file by file. A file
// opens beside its namesake, or alone when only one folder has it.
import { Banner, Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { useOpen } from "../app/open.ts";
import { plural, visible } from "../app/text.ts";
import { baseOf } from "../files/ops.ts";
import { byFolder, folderEntryTab, folderStateText } from "./model.ts";

export function CompareFoldersTab({ tab }: { tab: Extract<Tab, { kind: "compareFolders" }> }) {
  const app = useApp();
  const open = useOpen();
  const { treeTick, projectId } = useAppPick("treeTick", "projectId");
  const diff = useLoad(
    () => app.transport.call("files.compareFolders", { projectId: projectId!, checkout: tab.checkout, path: tab.path, to: tab.with }),
    [tab.path, tab.with, tab.checkout, treeTick],
  );
  const [left, right] = [tab.path || "the project", tab.with || "the project"];
  if (diff.error) return <Banner tone="error" title="Cannot compare the folders">{diff.error}</Banner>;
  if (!diff.value) return <Loading text="Comparing..." />;
  const { entries, skipped, truncated } = diff.value;
  return (
    <div class="file-tab compare-folders">
      <p class="muted compare-notes">
        {visible(right)} against {visible(left)}: {entries.length === 0 ? "no files differ" : truncated ? "more files differ than are listed" : entries.length === 1 ? "1 file differs" : `${entries.length} files differ`}.
        {skipped ? ` ${plural(skipped, "link or special file", "links or special files")} left out.` : ""}
        {truncated ? ` Only the first ${entries.length} are listed.` : ""}
      </p>
      {entries.length === 0 && <Placeholder>The folders hold the same files.</Placeholder>}
      <ul class="diff-rows compare-folder-list">
        {byFolder(entries).map((g) => (
          <li key={g.dir}>
            <span class="muted">{visible(g.dir || "/")}</span>
            <ul>
              {g.entries.map((e) => (
                <li key={e.path} class={`compare-${e.state}`}>
                  <a href="#" onClick={(ev) => (ev.preventDefault(), open(folderEntryTab(tab, e)))}>
                    {visible(baseOf(e.path))}
                  </a>{" "}
                  <span class="muted">{folderStateText[e.state]}</span>
                </li>
              ))}
            </ul>
          </li>
        ))}
      </ul>
    </div>
  );
}
