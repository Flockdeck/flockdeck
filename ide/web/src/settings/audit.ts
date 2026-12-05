// What the audit log page says about a line of the log.
import type { AuditEntry, Device } from "../../../proto/ts/proto.ts";

export const actions = [
  { value: "", label: "All events" },
  { value: "pair_link", label: "Pairing links" },
  { value: "pair", label: "Pairing" },
  { value: "verify", label: "Verifying" },
  { value: "role", label: "Role changes" },
  { value: "revoke", label: "Revoking" },
  { value: "connect", label: "Connections" },
  { value: "refused", label: "Refused" },
  { value: "expire", label: "Expiry" },
  { value: "enable", label: "Remote turned on" },
  { value: "disable", label: "Remote turned off" },
];

export function whatText(e: AuditEntry): string {
  const t = e.target;
  const said: Record<string, string> = {
    pair_link: "Made a pairing link",
    pair: `Paired ${t}`,
    verify: `Verified ${t}`,
    role: `Set ${t} to ${e.outcome === "owner" ? "owner" : "watch"}`,
    revoke: `Revoked ${t}`,
    connect: `${t} connected`,
    refused: `Refused: ${t}`,
    expire: `${t} expired`,
    enable: "Turned Remote on",
    disable: "Turned Remote off",
  };
  const text = (said[e.action] ?? `${e.action} ${t}`).trim();
  const why = e.outcome && e.outcome !== "ok" && e.action !== "role" ? ` (${e.outcome.replaceAll("_", " ")})` : "";
  const times = e.count && e.count > 1 ? `, ${e.count} times` : "";
  return text + why + times;
}

/** The time of a line from today, else its day. */
export function whenText(iso: string, now = new Date()): string {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return iso;
  return at.toDateString() === now.toDateString()
    ? at.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })
    : at.toLocaleDateString([], { day: "numeric", month: "short" });
}

export function matches(e: AuditEntry, who: string, filter: string): boolean {
  const f = filter.trim().toLowerCase();
  return !f || `${who} ${whatText(e)}`.toLowerCase().includes(f);
}

/** The listed device a line granted something to, if it can only mean one. The log names it, not its id. */
export function revocable(e: AuditEntry, devices: Device[], name: (d: Device) => string): Device | undefined {
  if (e.action !== "verify" && e.action !== "role") return undefined;
  if (e.action === "verify" && e.outcome !== "ok") return undefined;
  const found = devices.filter((d) => name(d) === e.target);
  return found.length === 1 ? found[0] : undefined;
}
