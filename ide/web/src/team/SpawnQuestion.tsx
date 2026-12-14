// Asks whether to start a helper when one asks to. The question loads the
// first time one comes, not with the first paint.
import { useApp, useAppPick } from "../app/ctx.ts";
import { lazy } from "../app/lazy.tsx";
import { useStore } from "../app/store.ts";
import { sharedTeam, useTeam } from "./state.ts";

const Ask = lazy(() => import("./SpawnAsk.tsx").then((m) => m.Ask), "");

export function SpawnAsk() {
  const app = useApp();
  const { dialog } = useAppPick("dialog", "conn");
  const pending = useTeam()?.pending ?? [];
  const { later } = useStore(sharedTeam(app).store);
  // Those put off wait in Team, where they are answered.
  const waiting = pending.filter((a) => !later.has(a.id));
  const ask = waiting[0];
  // One dialog at a time.
  if (!ask || dialog || app.readOnly) return null;
  return <Ask key={ask.id} ask={ask} waiting={waiting} />;
}
