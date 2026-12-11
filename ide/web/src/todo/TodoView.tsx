// The dock's TODO view: the TODO items of the checkout, by file. It searches
// again when files change, while it is shown.
import { useEffect, useRef, useState } from "preact/hooks";
import type { SearchHit } from "../../../proto/ts/proto.ts";
import { MaxSearchResults } from "../../../proto/ts/proto.ts";
import { Announce, ErrorText, Placeholder } from "../controls/index.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { plural } from "../app/text.ts";
import { todoSearch, type SearchState } from "../search/search.ts";
import { byFile } from "../files/byfile.ts";

// Changes on disk come in bursts, as when a branch is checked out.
const settle = 500;

export function TodoView() {
  const app = useApp();
  const { projectId = "", checkout, treeTick } = useAppPick("projectId", "checkout", "treeTick");
  const [found, setFound] = useState<{ hits: SearchHit[]; state: SearchState }>({ hits: [], state: "running" });
  // The first search runs at once and the ones after a change wait for quiet.
  const [first, setFirst] = useState(true);
  // What the view last said: a search after a change on disk that finds the same says nothing.
  const said = useRef("");
  useEffect(() => {
    if (!projectId) return;
    let search: { cancel(): void } | undefined;
    const timer = setTimeout(
      () => {
        setFirst(false);
        search = todoSearch(app.transport, { projectId, checkout }, (hits, state) => setFound((f) => (state === "running" && f.state !== "running" ? f : { hits, state })));
      },
      first ? 0 : settle,
    );
    return () => {
      clearTimeout(timer);
      search?.cancel();
    };
  }, [projectId, checkout, treeTick]);
  if (!projectId) return <Placeholder>Open a project to see its TODO items.</Placeholder>;
  const { hits, state } = found;
  const files = byFile(hits);
  const count = `${hits.length >= MaxSearchResults ? "First " : ""}${plural(hits.length, "item")} in ${plural(files.length, "file")}`;
  if (state === "done") said.current = hits.length ? count + "." : "No TODO items.";
  const announce = <Announce text={said.current} />;
  if (typeof state === "object") return <ErrorText>{state.error}</ErrorText>;
  if (state === "done" && hits.length === 0) {
    return (
      <>
        {announce}
        <Placeholder>No TODO items</Placeholder>
      </>
    );
  }
  return (
    <>
      {announce}
      <div>
        {count}
        {state === "running" && <span class="muted"> Searching...</span>}
      </div>
      {files.map((f) => (
        <div key={f.path} role="group" aria-label={f.path}>
          <b>{f.path}</b>
          {f.items.map((h) => (
            <button
              key={`${h.line}:${h.col}`}
              type="button"
              class="lsp-row"
              onClick={() => app.open({ kind: "file", path: h.path, checkout, line: h.line, col: h.col })}
            >
              <span class="muted">{h.line}</span>
              <span>{h.text.trim()}</span>
            </button>
          ))}
        </div>
      ))}
    </>
  );
}
