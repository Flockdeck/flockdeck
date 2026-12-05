// What the audit log's lines say, in words.
import type { AuditEntry, Device } from "../../../proto/ts/proto.ts";
import { who } from "../devices/model.ts";

const did: Record<string, string> = {
  pair_link: "Made a pairing link",
  pair: "Paired",
  verify: "Verified",
  role: "Changed the role of",
  revoke: "Revoked",
  connect: "Connected",
  refused: "Refused",
  expire: "Expired",
  enable: "Turned remote access on",
  disable: "Turned remote access off",
};

export const actions = Object.keys(did);
export const actionName = (action: string) => did[action] ?? action;

export function auditText(e: AuditEntry, devices: Device[]): string {
  const target = e.target ? who(e.target, devices) : "";
  const outcome = e.outcome && e.outcome !== "ok" ? ` (${e.outcome.replaceAll("_", " ")})` : "";
  const count = e.count && e.count > 1 ? `, ${e.count} times` : "";
  return [actionName(e.action), target].filter(Boolean).join(" ") + outcome + count;
}

/** Today's lines show the time, older ones the day. */
export function auditTime(at: string, now = new Date()): string {
  const d = new Date(at);
  return d.toDateString() === now.toDateString()
    ? d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })
    : d.toLocaleDateString([], { day: "numeric", month: "short" });
}
