// How Pull brings in a branch that has moved on too, once chosen, with the
// way to be asked again: beside Pull at the desk and on the phone.
import { useApp, useAppPick } from "../app/ctx.ts";
import { setPullMode } from "./pullmode.ts";
import { OwnerButton } from "../app/owner.tsx";

export function PullModeNote(p: { class?: string }) {
  const app = useApp();
  useAppPick("projects", "projectId");
  const mode = app.project?.pullMode;
  if (!mode) return null;
  return (
    <span class={p.class ?? "muted"}>
      Pull {mode === "merge" ? "merges" : "rebases"} here.{" "}
      <OwnerButton small variant="link" onClick={() => void app.attempt(() => setPullMode(app, app.project!.id, undefined))}>
        Ask again
      </OwnerButton>
    </span>
  );
}
