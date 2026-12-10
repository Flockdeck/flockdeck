// What the window says about usage.
import type { SessionUsage, Usage, UsageWindow } from "../../../proto/ts/proto.ts";
import { clock } from "../app/time.ts";

const names: Record<string, string> = { five_hour: "5 hour limit", seven_day: "Weekly limit" };

export const windowName = (w: UsageWindow) => names[w.name] ?? w.name;

export function resets(at: number | undefined, now = new Date()): string {
  if (!at) return "";
  const when = new Date(at * 1000);
  return when.toDateString() === now.toDateString()
    ? `resets ${clock(when)}`
    : `resets ${when.toLocaleDateString([], { weekday: "long" })}`;
}

/** The toolbar chip, and the phone's line. */
export function chipText(u: Usage | undefined, short: boolean): string {
  const five = u?.windows.find((w) => w.name === "five_hour");
  const week = u?.windows.find((w) => w.name === "seven_day");
  const parts = [five && `5h ${five.percent}%`, !(short && five) && week && `week ${week.percent}%`].filter(Boolean);
  return parts.length ? parts.join(" · ") : "Usage";
}

export const totalCost = (u: Usage | undefined) => u?.sessions.reduce((sum, s) => sum + (s.costUsd ?? 0), 0) ?? 0;

/** What the sessions have cost together, for the toolbar chip. */
export function spent(u: Usage | undefined): string {
  const total = totalCost(u);
  return total > 0 ? `~$${total.toFixed(2)}` : "";
}

export const cost = (s: SessionUsage | undefined) => (s?.costUsd ? `~$${s.costUsd.toFixed(2)}` : "");

export const context = (s: SessionUsage | undefined) => (s?.contextPercent === undefined ? "" : `${s.contextPercent}%`);

/** The session header's part: "Opus 5.5, context 31%, ~$0.84", or empty. The
 * model is the one the status line names, which /model may have changed. */
export const headLine = (s: SessionUsage | undefined) =>
  [s?.model, context(s) && `context ${context(s)}`, cost(s)].filter(Boolean).join(", ");

/** Session info's "Model and mode": the model running now when the status
 * line has named it, else the --model the session was started with. */
export function modelLine(launch: string | undefined, now: string | undefined, mode: string | undefined): string {
  const started = launch || "Claude's own";
  const m = mode || "your setting";
  if (!now) return `${started}, ${m} (set at start; change with /model)`;
  return now === launch ? `${now}, ${m}` : `${now} (started with ${started}), ${m}`;
}
