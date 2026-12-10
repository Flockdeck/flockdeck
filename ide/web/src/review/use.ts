// What the review views read. Each reads it again after a check or a commit.
import { useEffect, useState } from "preact/hooks";
import type { ChecksState, MergeState } from "../../../proto/ts/proto.ts";
import { useApp, useAppState, useLatest } from "../app/ctx.ts";
import { stoppedWorking, vcsTouches } from "./model.ts";

function useReading<T>(checkout: string, skip: boolean, read: (at: { projectId: string; checkout: string }) => Promise<T>) {
  const app = useApp();
  const { projectId, conn } = useAppState();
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
    if (conn.status !== "connected" || skip || !projectId) return;
    void again();
    const at = { projectId, checkout };
    const root = () => app.project?.root ?? "";
    // A commit in this checkout, or a change to the branch it merges into,
    // makes earlier results old. A session may commit with git itself, which
    // the host does not report, so its turn ending reads again too.
    const stopped = stoppedWorking(app.state.sessions ?? [], at, root);
    const offs = [
      app.transport.on("check.changed", (r) => r.projectId === projectId && void again()),
      app.transport.on("vcs.changed", (e) => vcsTouches(e, at, root()) && void again()),
      app.transport.on("session.changed", (s) => stopped(s) && void again()),
    ];
    return () => offs.forEach((off) => off());
  }, [projectId, checkout, conn.status]);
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
