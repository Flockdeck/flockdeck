// p-review's summary of the project's checks on the commit shown.
import type { ChecksState } from "../../../../proto/ts/proto.ts";

export function checksLine(c: ChecksState | undefined): { title: string; note: string } | undefined {
  if (!c?.present || c.runs.length === 0) return undefined;
  const running = c.runs.filter((r) => r.running).length;
  const failed = c.runs.filter((r) => !r.running && r.exit !== 0).length;
  const passed = c.runs.length - running - failed;
  const title = `${passed} ${passed === 1 ? "check" : "checks"} passed`;
  const note = [failed ? `${failed} failed` : "", running ? `${running} running` : ""].filter(Boolean).join(", ");
  return { title, note };
}
