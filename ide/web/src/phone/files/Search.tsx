// p-files' search field and x-p-search: names and text, and a result opens the
// file at its line.
import { useEffect, useState } from "preact/hooks";
import type { SearchHit } from "../../../../proto/ts/proto.ts";
import { useApp, useAppState } from "../../app/ctx.ts";
import { Placeholder } from "../../controls/index.ts";
import { fileKey, isDirty } from "../../files/buffers.ts";
import { useStore } from "../../app/store.ts";
import { rank, textSearch, type SearchState } from "../../search/search.ts";
import { ProjectPick } from "./ProjectPick.tsx";

export function Search(p: { query: string; onQuery: (q: string) => void; onOpen: (path: string, line?: number) => void }) {
  const app = useApp();
  const { projectId, treeTick, conn } = useAppState();
  const buffers = useStore(app.buffers.store).all;
  const [names, setNames] = useState<string[]>();
  const [found, setFound] = useState<{ query: string; hits: SearchHit[]; state: SearchState }>();
  const query = p.query.trim();

  useEffect(() => {
    if (!projectId || conn.status !== "connected") return;
    app.transport.call("files.names", { projectId, checkout: "" }).then(
      (r) => setNames(r.paths),
      () => setNames([]),
    );
  }, [projectId, treeTick, conn.status]);

  useEffect(() => {
    if (!projectId || !query) return setFound(undefined);
    let search: { cancel(): void } | undefined;
    const t = setTimeout(() => {
      search = textSearch(app.transport, { projectId, checkout: "", query, caseSensitive: false }, (hits, state) => setFound({ query, hits, state }));
    }, 300);
    return () => {
      clearTimeout(t);
      search?.cancel();
    };
  }, [projectId, query]);

  const matches = rank(query, names ?? [], (n) => n, 50);
  const current = found?.query === query ? found : undefined;
  const state = current?.state ?? "running";
  const unsaved = Object.values(buffers).filter((b) => isDirty(b) && b.ref.projectId === projectId);

  const file = (path: string, note?: string) => (
    <button key={path} type="button" class="phone-result" onClick={() => p.onOpen(path)}>
      <span>{path}</span>
      {note && <span class="muted">{note}</span>}
    </button>
  );

  return (
    <div class="phone-search">
      <div class="phone-search-head">
        <ProjectPick />
        <input
          class="input"
          type="search"
          aria-label="Search files and text"
          placeholder="Search files and text"
          autocapitalize="off"
          value={p.query}
          onInput={(e) => p.onQuery(e.currentTarget.value)}
        />
      </div>
      {!projectId && <Placeholder>No project is open.</Placeholder>}
      {!query && unsaved.map((b) => file(b.ref.path, "unsaved changes"))}
      {!query && matches.filter((n) => !unsaved.some((b) => fileKey(b.ref) === fileKey({ projectId: projectId!, checkout: "", path: n }))).map((n) => file(n))}
      {query && (
        <>
          {matches.map((n) => file(n))}
          {current?.hits.map((h) => (
            <button key={`${h.path}:${h.line}`} type="button" class="phone-result" onClick={() => p.onOpen(h.path, h.line)}>
              <span class="muted">
                {h.path}:{h.line}
              </span>
              <code>{h.text.trim().slice(0, 200)}</code>
            </button>
          ))}
          {state === "running" && <Placeholder>Searching...</Placeholder>}
          {state === "done" && current?.hits.length === 0 && matches.length === 0 && <Placeholder>No matches</Placeholder>}
          {typeof state === "object" && <Placeholder>{state.error}</Placeholder>}
        </>
      )}
    </div>
  );
}
