// The file names the command box matches. A host from minor 7 finds them as
// each query is typed, sending those git tracks first; an older one sends
// every name at once, which in a repository of 100,000 files stopped at
// 26,775 of them after six seconds.
import { useEffect, useState } from "preact/hooks";
import { useLoad, type LoadOptions } from "../app/load.ts";
import { hostHas } from "../app/hostcaps.ts";
import type { Controller } from "../app/controller.ts";
import { fileFind } from "./search.ts";

/** The most names a find reads: the box ranks them all at each key. */
export const maxFound = 20_000;
/** With no query the box shows the first few names, so no more are read. */
const firstNames = 50;

export interface FileNames {
  value?: string[];
  /** Why the names could not be read, as thrown. */
  error?: unknown;
}

/**
 * The names for query. For an older host's whole list, follow is when it is
 * read again and paused holds that back, as useLoad does; a host that finds
 * is asked for each query, the empty one included.
 */
export function useFileNames(
  app: Controller,
  projectId: string | undefined,
  checkout: string,
  query: string,
  typingPause: number,
  load: Pick<LoadOptions, "paused" | "follow"> = {},
): FileNames {
  const finds = hostHas(app, "findFiles");
  const all = useLoad(() => app.transport.call("files.names", { projectId: projectId!, checkout }).then((r) => r.paths), [projectId, checkout], {
    ...load,
    skip: !projectId || finds,
  });
  const [found, setFound] = useState<FileNames>({});
  useEffect(() => setFound({}), [projectId, checkout]);
  useEffect(() => {
    if (!finds || !projectId) return;
    let find: { cancel(): void } | undefined;
    // The names of the last query stay until this one's come: the box ranks
    // them by this query, and a longer query matches fewer of them.
    const t = setTimeout(
      () => {
        find = fileFind(app.transport, { projectId, checkout, query }, query ? maxFound : firstNames, (paths, state) => {
          if (typeof state === "object") return setFound({ error: state.error });
          if (paths.length > 0 || state === "done") setFound({ value: paths });
        });
      },
      query ? typingPause : 0,
    );
    return () => {
      clearTimeout(t);
      find?.cancel();
    };
  }, [finds, projectId, checkout, query]);
  return finds ? found : all;
}
