// What the window says about usage.
import type { SessionUsage, Usage, UsageWindow } from "../../../proto/ts/proto.ts";

const names: Record<string, string> = { five_hour: "5 hour limit", seven_day: "Weekly limit" };

export const windowName = (w: UsageWindow) => names[w.name] ?? w.name;

export function resets(at: number | undefined, now = new Date()): string {
  if (!at) return "";
  const when = new Date(at * 1000);
  return when.toDateString() === now.toDateString()
    ? `resets ${when.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })}`
    : `resets ${when.toLocaleDateString([], { weekday: "long" })}`;
}

/** The toolbar chip, and the phone's line. */
export function chipText(u: Usage | undefined, short: boolean): string {
  const five = u?.windows.find((w) => w.name === "five_hour");
  const week = u?.windows.find((w) => w.name === "seven_day");
  const parts = [five && `5h ${five.percent}%`, !(short && five) && week && `week ${week.percent}%`].filter(Boolean);
  return parts.length ? parts.join(" · ") : "Usage";
}

/** What the sessions have cost together, for the toolbar chip. */
export function spent(u: Usage | undefined): string {
  const total = u?.sessions.reduce((sum, s) => sum + (s.costUsd ?? 0), 0) ?? 0;
  return total > 0 ? `~$${total.toFixed(2)}` : "";
}

export const cost = (s: SessionUsage | undefined) => (s?.costUsd ? `~$${s.costUsd.toFixed(2)}` : "");

export const context = (s: SessionUsage | undefined) => (s?.contextPercent === undefined ? "" : `${s.contextPercent}%`);

/** The session header's part: "context 31%, ~$0.84", or empty. */
export const headLine = (s: SessionUsage | undefined) => [context(s) && `context ${context(s)}`, cost(s)].filter(Boolean).join(", ");
