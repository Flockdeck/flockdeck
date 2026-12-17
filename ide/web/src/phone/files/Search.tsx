// The search field of Files: names and text, and a result opens the
// file at its line.
import type { ComponentChildren } from "preact";
import { useEffect, useState } from "preact/hooks";
import type { SearchHit } from "../../../../proto/ts/proto.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { errorText } from "../../app/errors.ts";
import { HostError } from "../../net/transport.ts";
import { onFilesChanged } from "../../compare/follow.ts";
import { Placeholder } from "../../controls/index.ts";
import { fileKey, goneText } from "../../files/buffers.ts";
import { useUnsaved } from "../../files/held.ts";
import { byFile, capped, capText, rank, textSearch, type SearchState } from "../../search/search.ts";
import { scopeText } from "../../search/scope.ts";
import { plural } from "../../app/text.ts";
import { useMask } from "../../search/mask.ts";
import { useFileNames } from "../../search/names.ts";
import { MaskField } from "../../search/MaskField.tsx";
import { ProjectPick } from "./ProjectPick.tsx";
import { visible } from "../../app/text.ts";
import { NoProject } from "../start/NoProject.tsx";

// A search waits this long after the last key. Longer than at the desk: a phone types slower.
const typingPause = 300;

export function Search(p: {
  query: string;
  onQuery: (q: string) => void;
  onOpen: (path: string, line?: number) => void;
  /** An open file, shown under the field in place of the results. */
  file?: ComponentChildren;
}) {
  const app = useApp();
  const { projectId, sessions, repos, projects } = useAppPick("projectId", "sessions", "repos", "projects");
  const [found, setFound] = useState<{ query: string; hits: SearchHit[]; state: SearchState }>();
  const query = p.query.trim();
  // The project's mask, as the desk's search box keeps it.
  const [mask, setMask] = useMask(projectId);

  // A failed read shows no names, and the text search still works. Changes
  // on disk read an older host's names again once a search needs them.
  const { value: names, error: unread } = useFileNames(app, projectId, "", query, typingPause, {
    paused: !query,
    follow: (again) => [onFilesChanged(app.transport, projectId, "", again)],
  });
  // The project's folder gone says so, with what to do, where the list would be empty.
  const root = projects?.find((x) => x.id === projectId)?.root ?? "";
  const gone = unread instanceof HostError && unread.code === "not_found" ? goneText(root, "in Projects on the machine") : undefined;

  useEffect(() => {
    if (!projectId || !query) return setFound(undefined);
    let search: { cancel(): void } | undefined;
    const t = setTimeout(() => {
      search = textSearch(app.transport, { projectId, checkout: "", query, caseSensitive: false, mask }, (hits, state) => setFound({ query, hits, state }));
    }, typingPause);
    return () => {
      clearTimeout(t);
      search?.cancel();
    };
  }, [projectId, query, mask]);

  const matches = rank(query, names ?? [], (n) => n, 50);
  const current = found?.query === query ? found : undefined;
  const state = current?.state ?? "running";
  const unsaved = useUnsaved((b) => b.ref.projectId === projectId).map((k) => app.buffers.get(k)!);

  const file = (path: string, note?: string) => (
    <button key={path} type="button" class="phone-result" onClick={() => p.onOpen(path)}>
      <span>{visible(path)}</span>
      {note && <span class="muted">{note}</span>}
    </button>
  );

  return (
    <div class="phone-search">
      <div class="phone-search-head">
        {!p.file && <ProjectPick />}
        <input
          class="input"
          type="search"
          aria-label="Search files and text"
          placeholder="Search files and text"
          autocapitalize="off"
          value={p.query}
          onInput={(e) => p.onQuery(e.currentTarget.value)}
        />
        <MaskField class="input" mask={mask} onMask={setMask} />
        {projectId && query && <p class="muted phone-search-scope">{scopeText(app.project, "", sessions, repos)}</p>}
      </div>
      {p.file || (
        <>
          {!projectId && <NoProject />}
          {!query && gone && <Placeholder>{gone}</Placeholder>}
          {!query && unsaved.map((b) => file(b.ref.path, "unsaved changes"))}
          {!query && matches.filter((n) => !unsaved.some((b) => fileKey(b.ref) === fileKey({ projectId: projectId!, checkout: "", path: n }))).map((n) => file(n))}
          {query && (
            <>
              {matches.map((n) => file(n))}
              {current && capped(current.hits) && <p class="muted">{capText}</p>}
              {byFile(current?.hits ?? []).map((f) => (
                <section class="phone-hits" key={f.path} aria-label={visible(f.path)}>
                  <h3 class="phone-hits-file">
                    <span>{visible(f.path)}</span> <span class="muted">{plural(f.hits.length, "match", "matches")}</span>
                  </h3>
                  {f.hits.map((h) => (
                    <button key={`${h.line}:${h.col}`} type="button" class="phone-result" aria-label={`Line ${h.line}: ${h.text.trim().slice(0, 200)}`} onClick={() => p.onOpen(h.path, h.line)}>
                      <span class="muted">Line {h.line}</span>
                      <code>{h.text.trim().slice(0, 200)}</code>
                    </button>
                  ))}
                </section>
              ))}
              {state === "running" && <Placeholder>Searching...</Placeholder>}
              {state === "done" && current?.hits.length === 0 && matches.length === 0 && <Placeholder>No matches</Placeholder>}
              {typeof state === "object" && <Placeholder>{errorText(state.error, app.machine)}</Placeholder>}
            </>
          )}
        </>
      )}
    </div>
  );
}
