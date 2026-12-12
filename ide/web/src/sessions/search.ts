// Searching what was said in a project's conversations, on the desk and the phone.
import { useEffect, useState } from "preact/hooks";
import type { SessionSearchResult } from "../../../proto/ts/proto.ts";
import { useApp } from "../app/ctx.ts";

/** A search is two characters or more. */
export const searching = (query: string) => query.trim().length >= 2;

/** What the project's conversations said of the query, read a moment after typing stops. */
export function useSearch(projectId: string | undefined, query: string, reads: number): SessionSearchResult | undefined {
  const app = useApp();
  const [found, setFound] = useState<SessionSearchResult>();
  const q = query.trim();
  useEffect(() => {
    setFound(undefined);
    if (!projectId || !searching(q)) return;
    let current = true;
    const t = setTimeout(() => {
      void app.attempt(async () => {
        const r = await app.transport.call("sessions.search", { projectId, query: q });
        if (current) setFound(r);
      });
    }, 250);
    return () => {
      current = false;
      clearTimeout(t);
    };
  }, [projectId, q, reads]);
  return found;
}

