// Searching what was said in a project's conversations, on the desk and the phone.
import { useEffect, useState } from "preact/hooks";
import type { SessionSearchResult } from "../../../proto/ts/proto.ts";
import { useApp } from "../app/ctx.ts";
import { errorText } from "../app/errors.ts";
import { sentence } from "../app/text.ts";

/** A search is two characters or more. */
export const searching = (query: string) => query.trim().length >= 2;

/** What a search found, or why it could not be read. */
export interface Search {
  result?: SessionSearchResult;
  error?: string;
}

/** What the project's conversations said of the query, read a moment after typing stops. */
export function useSearch(projectId: string | undefined, query: string, reads: number): Search {
  const app = useApp();
  const [found, setFound] = useState<Search>({});
  const q = query.trim();
  useEffect(() => {
    setFound({});
    if (!projectId || !searching(q)) return;
    let current = true;
    const t = setTimeout(() => {
      app.transport.call("sessions.search", { projectId, query: q }).then(
        (result) => current && setFound({ result }),
        (e: unknown) => current && setFound({ error: sentence(errorText(e, app.machine)) }),
      );
    }, 250);
    return () => {
      current = false;
      clearTimeout(t);
    };
  }, [projectId, q, reads]);
  return found;
}
