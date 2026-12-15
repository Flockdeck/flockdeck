// The dock's TODO view: the TODO items of the checkout, by file. It searches
// again when files change, while it is shown.
import { useEffect, useRef, useState } from "preact/hooks";
import type { SearchHit } from "../../../proto/ts/proto.ts";
import { MaxSearchResults } from "../../../proto/ts/proto.ts";
import { Announce, ErrorText, Input, Placeholder, Segmented } from "../controls/index.ts";
import { inScope, matching, noTodos, todoScopes } from "./model.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { errorText } from "../app/errors.ts";
import { plural, visible } from "../app/text.ts";
import { todoSearch, type SearchState } from "../search/search.ts";
import { byFile } from "../files/byfile.ts";

// Changes on disk come in bursts, as when a branch is checked out.
const settle = 500;

/**
 * Runs a search at once, and again settle after a change. Changes that come
 * while it waits or searches do not put it off, so files that never stop
 * changing, such as a log a session writes, still let the view catch up.
 */
function searchAgain(start: (done: () => void) => { cancel(): void }) {
  let search: { cancel(): void } | undefined;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let stale = false;
  const run = () => {
    timer = undefined;
    stale = false;
    search = start(() => {
      search = undefined;
      if (stale) changed();
    });
  };
  const changed = () => {
    if (search) stale = true;
    else timer ??= setTimeout(run, settle);
  };
  run();
  return {
    changed,
    stop() {
      clearTimeout(timer);
      search?.cancel();
    },
  };
}

export function TodoView() {
  const app = useApp();
  const { projectId = "", checkout, treeTick, todoScope, status } = useAppPick("projectId", "checkout", "treeTick", "todoScope", "status", "layout");
  const [found, setFound] = useState<{ hits: SearchHit[]; state: SearchState }>({ hits: [], state: "running" });
  // Narrows a long list by words of the items or their files, such as FIXME or a name.
  const [query, setQuery] = useState("");
  // What the view last said: a search after a change on disk that finds the same says nothing.
  const said = useRef("");
  const changed = useRef<(() => void) | undefined>(undefined);
  useEffect(() => {
    if (!projectId) return;
    const again = searchAgain((done) =>
      todoSearch(app.transport, { projectId, checkout }, (hits, state) => {
        setFound((f) => (state === "running" && f.state !== "running" ? f : { hits, state }));
        if (state !== "running") done();
      }),
    );
    changed.current = again.changed;
    return again.stop;
  }, [projectId, checkout]);
  const ticks = useRef(treeTick);
  useEffect(() => {
    if (ticks.current !== treeTick) changed.current?.();
    ticks.current = treeTick;
  }, [treeTick]);
  if (!projectId) return <Placeholder>Open a project to see its TODO items.</Placeholder>;
  const shownTab = app.activeTab();
  const file = shownTab?.kind === "file" && shownTab.checkout === checkout ? shownTab.path : undefined;
  const changedFiles = new Set(typeof status === "object" ? status.changes.map((c) => c.path) : []);
  const all = found.hits;
  const scoped = inScope(all, todoScope, file, changedFiles);
  const hits = matching(scoped, query);
  const { state } = found;
  const files = byFile(hits);
  const count = `${all.length >= MaxSearchResults ? "First " : ""}${plural(hits.length, "item")} in ${plural(files.length, "file")}`;
  if (state === "done") said.current = hits.length ? count + "." : (query.trim() ? "No TODO items match the filter" : noTodos(todoScope)) + ".";
  const announce = <Announce text={said.current} />;
  const scope = (
    <>
      <Segmented label="Show TODO items of" value={todoScope} options={todoScopes} onChange={(s) => app.store.set({ todoScope: s })} />
      {(scoped.length > 0 || query) && <Input label="Filter TODO items" query value={query} onInput={setQuery} />}
    </>
  );
  if (typeof state === "object") return <ErrorText>{errorText(state.error, app.machine)}</ErrorText>;
  if (state === "done" && hits.length === 0 && query.trim()) {
    return (
      <>
        {announce}
        {scope}
        <Placeholder action={{ label: "Clear filter", run: () => setQuery("") }}>No TODO items match the filter.</Placeholder>
      </>
    );
  }
  if (state === "done" && hits.length === 0) {
    return (
      <>
        {announce}
        {scope}
        <Placeholder action={todoScope === "project" ? undefined : { label: "Show the whole project", run: () => app.store.set({ todoScope: "project" }) }}>{noTodos(todoScope)}</Placeholder>
      </>
    );
  }
  return (
    <>
      {announce}
      {scope}
      <div>
        {count}
        {state === "running" && <span class="muted"> Searching...</span>}
      </div>
      {files.map((f) => (
        <div key={f.path} role="group" aria-label={f.path}>
          <b>{visible(f.path)}</b>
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
