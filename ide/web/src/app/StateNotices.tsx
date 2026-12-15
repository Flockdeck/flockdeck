// The state files the host could not read and moved aside: one notice each,
// saying what was lost and where the old file is kept, until dismissed. Their
// code loads when there is one, not with the first paint.
import { useAppPick } from "./ctx.ts";
import { lazy } from "./lazy.tsx";

const List = lazy(() => import("./StateNoticeList.tsx").then((m) => m.StateNoticeList), "");

export function StateNotices() {
  const { stateNotices } = useAppPick("stateNotices");
  return stateNotices.length > 0 ? <List /> : null;
}
