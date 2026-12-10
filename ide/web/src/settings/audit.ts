// What the audit log page says about a line of the log.
import type { AuditEntry, Device } from "../../../proto/ts/proto.ts";
import { versionName } from "../app/text.ts";
import { clock, day } from "../app/time.ts";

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
  { value: "enable", label: "Remote access turned on" },
  { value: "disable", label: "Remote access turned off" },
  { value: "merge", label: "Merges" },
  { value: "restart", label: "Restarts" },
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
    enable: "Turned remote access on",
    disable: "Turned remote access off",
    "remote on": `Turned remote access on (${t})`,
    "remote off": "Turned remote access off",
    "billing link": "Asked for a link to billing",
    "remove desktop": `Removed ${t} from the account`,
    "join code": "Made a join code for another computer",
    "email pairing": `Set pairing by email to ${t === "link+code" ? "a link and a code" : t === "link" ? "a link" : "off"}`,
    update: `Updated Flockdeck to ${versionName(t)}`,
    restart: "Restarted Flockdeck",
    quit: "Quit Flockdeck",
    merge: t.replace(/^([0-9a-f]{7})[0-9a-f]* into (.*)$/, "Merged commit $1 into $2"),
    checks_allow: `Allowed the checks of ${t.split(/[\/]/).pop()}`,
    key_set: `Saved the API key ${t}`,
    key_remove: `Removed the API key ${t}`,
    role_save: `Saved the role ${t}`,
    role_delete: `Deleted the role ${t}`,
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
    ? clock(at)
    : day(at);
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
