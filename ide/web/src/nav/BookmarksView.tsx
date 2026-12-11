// The dock's Bookmarks view: the project's bookmarks by file, each with its
// mnemonic and the text of its line when the file is open.
import { Button, Placeholder } from "../controls/index.ts";
import { isMac, useApp, useAppPick } from "../app/ctx.ts";
import { useStore } from "../app/store.ts";
import { bindingOf, changedOn, comboLabel } from "../settings/model.ts";
import { fileKey } from "../files/buffers.ts";
import { byFile } from "./places.ts";

export function BookmarksView() {
  const app = useApp();
  const { projectId = "", settings } = useAppPick("projectId", "settings");
  const { bookmarks } = useStore(app.nav.store);
  const texts = useStore(app.buffers.store).all;
  if (bookmarks.length === 0) {
    return <Placeholder>No bookmarks. {comboLabel(bindingOf("toggleBookmark", changedOn(settings)), isMac())} bookmarks the caret's line.</Placeholder>;
  }
  const lineText = (checkout: string, path: string, line: number) => texts[fileKey({ projectId, checkout, path })]?.text.split("\n")[line - 1]?.trim() ?? "";
  return (
    <>
      {byFile(bookmarks).map((f) => (
        <div key={`${f.checkout}:${f.path}`} role="group" aria-label={f.path}>
          <b>{f.path}</b>
          {f.marks.map((m) => (
            <div key={m.line} class="bookmark-row">
              <button type="button" class="lsp-row" onClick={() => app.open({ kind: "file", path: m.path, checkout: m.checkout, line: m.line, col: m.col })}>
                <span class="muted">{m.mnemonic ? `${m.mnemonic} ${m.line}` : m.line}</span>
                <span>{lineText(m.checkout, m.path, m.line)}</span>
              </button>
              <Button small variant="link" label={`Remove the bookmark on line ${m.line} of ${m.path}`} onClick={() => app.nav.removeBookmark(m)}>
                Remove
              </Button>
            </div>
          ))}
        </div>
      ))}
    </>
  );
}
