// What the review views read. Each reads it again after a check or a commit.
import { useEffect, useState } from "preact/hooks";
import type { ChecksState, MergeState } from "../../../proto/ts/proto.ts";
import { useApp, useAppState, useLatest } from "../app/ctx.ts";

function useReading<T>(checkout: string, skip: boolean, read: (at: { projectId: string; checkout: string }) => Promise<T>) {
  const app = useApp();
  const { projectId, conn, status } = useAppState();
  const [value, setValue] = useState<T>();
  const [error, setError] = useState<string>();
  const ask = useLatest();
  const again = async () => {
    const wanted = ask();
    try {
      const found = await read({ projectId: projectId!, checkout });
      if (!wanted()) return;
      setValue(() => found);
      setError(undefined);
    } catch (e) {
      if (wanted()) setError((e as Error).message);
    }
  };
  useEffect(() => {
    if (conn.status !== "connected" || skip) return;
    void again();
    return app.transport.on("check.changed", (r) => r.projectId === projectId && void again());
    // git status is read again after a commit, which makes earlier results old.
  }, [projectId, checkout, conn.status, status]);
  return { value, error, setError, again };
}

export function useChecks(checkout: string) {
  const app = useApp();
  return useReading<ChecksState>(checkout, false, (at) => app.transport.call("checks.get", at));
}

/** Merging is the Owner's, so a watcher reads nothing. */
export function useMerge(checkout: string) {
  const app = useApp();
  return useReading<MergeState>(checkout, app.watchOnly, (at) => app.transport.call("vcs.mergePreview", at));
}
