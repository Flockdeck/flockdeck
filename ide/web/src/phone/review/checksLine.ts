// A summary of the project's checks on the commit shown.
import type { ChecksState } from "../../../../proto/ts/proto.ts";
import { plural } from "../../app/text.ts";

export function checksLine(c: ChecksState | undefined): { title: string; note: string } | undefined {
  if (!c?.present || c.runs.length === 0) return undefined;
  const running = c.runs.filter((r) => r.running).length;
  const failed = c.runs.filter((r) => !r.running && r.exit !== 0).length;
  const passed = c.runs.length - running - failed;
  const title = `${plural(passed, "check")} passed`;
  const note = [failed ? `${failed} failed` : "", running ? `${running} running` : ""].filter(Boolean).join(", ");
  return { title, note };
}
