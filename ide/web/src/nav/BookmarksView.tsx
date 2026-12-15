// The dock's Bookmarks view: the project's bookmarks by file, each with its
// mnemonic and the text of its line when the file is open. The list is one
// Tab stop: Up and Down move, Enter goes to a bookmark and Delete removes it.
import { useCallback, useRef } from "preact/hooks";
import { Placeholder } from "../controls/index.ts";
import { focusNearWhenGone } from "../controls/opener.ts";
import { useRoving } from "../app/roving.ts";
import { listKeyDown } from "../app/arrows.ts";
import { isMac, useApp, useAppPick } from "../app/ctx.ts";
import { useStore } from "../app/store.ts";
import { bindingOf, changedOn, comboLabel } from "../settings/model.ts";
import { heldLine } from "../files/buffers.ts";
import { byFile } from "../files/byfile.ts";
import { visible } from "../app/text.ts";

export function BookmarksView() {
  const app = useApp();
  const { projectId = "", settings } = useAppPick("projectId", "settings");
  const { bookmarks } = useStore(app.desk.nav.store);
  const texts = useStore(app.buffers.store).all;
  const box = useRef<HTMLDivElement>(null);
  useRoving(box, ".bookmark-item");
  const keyDown = useCallback((e: KeyboardEvent) => listKeyDown(e, box.current, ".bookmark-item"), []);
  if (bookmarks.length === 0) {
    return <Placeholder>No bookmarks. {comboLabel(bindingOf("toggleBookmark", changedOn(settings)), isMac())} bookmarks the caret's line.</Placeholder>;
  }
  return (
    <div ref={box}>
      {byFile(bookmarks).map((f) => (
        <div key={`${f.checkout}:${f.path}`} role="group" aria-label={f.path}>
          <b>{visible(f.path)}</b>
          {f.items.map((m) => (
            <div key={m.line} class="bookmark-row">
              <button
                type="button"
                class="lsp-row bookmark-item"
                data-key={`${m.checkout}:${m.path}:${m.line}`}
                onClick={() => app.open({ kind: "file", path: m.path, checkout: m.checkout, line: m.line, col: m.col })}
                onKeyDown={(e) => {
                  if (e.key !== "Delete") return keyDown(e);
                  e.preventDefault();
                  focusNearWhenGone(e.currentTarget.parentElement, ".bookmark-item");
                  app.desk.nav.removeBookmark(m);
                }}
              >
                <span class="muted">
                  {m.mnemonic ? `${m.mnemonic} ` : ""}
                  <span class="sr">line </span>
                  {m.line}
                </span>
                <span>{heldLine(texts, { projectId, checkout: m.checkout, path: m.path }, m.line)}</span>
              </button>
              {/* For the mouse: Delete on the row does it from the keyboard. */}
              <button type="button" class="link btn-small" tabIndex={-1} aria-label={`Delete the bookmark on line ${m.line} of ${visible(m.path)}`} aria-keyshortcuts="Delete" onClick={() => app.desk.nav.removeBookmark(m)}>
                Delete
              </button>
            </div>
          ))}
        </div>
      ))}
    </div>
  );
}
