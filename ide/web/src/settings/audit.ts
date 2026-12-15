// What the audit log page says about a line of the log.
import type { AuditAction, AuditEntry, Device } from "../../../proto/ts/proto.ts";
import { AuditGroups, type AuditGroupName } from "../../../proto/ts/audit.ts";
import type { SelectOption } from "../controls/index.ts";
import { versionName } from "../app/text.ts";
import { clock, day } from "../app/time.ts";

// A filter's name for each action the host writes. Typed by the host's list,
// so an action it adds does not build until it is named here.
const filterNames: Record<AuditAction, string> = {
  pair_link: "Pairing links",
  pair: "Pairing",
  email_pairing: "Pairing by email turned on or off",
  verify: "Verifying",
  confirm: "Devices confirmed",
  role: "Role changes",
  revoke: "Revoking",
  connect: "Connections",
  refused: "Refused",
  expire: "Expiry",
  enable: "Remote access turned on",
  disable: "Remote access turned off",
  "remote on": "Remote access turned on for the account",
  "remote off": "Remote access turned off for the account",
  "billing link": "Billing links",
  "join code": "Join codes for another desktop",
  "remove desktop": "Desktops removed",
  "delete account": "Account deleted",
  update: "Updates",
  restart: "Restarts",
  quit: "Quits",
  autostart_on: "Start at sign-in turned on",
  autostart_off: "Start at sign-in turned off",
  merge: "Merges",
  checks_allow: "Checks allowed",
  "delete branch": "Branches deleted",
  "discard branch": "Work discarded",
  "discard detached tree": "Worktrees with no branch discarded",
  "discard uncommitted work": "Uncommitted work kept before a discard",
  key_set: "API keys saved",
  key_remove: "API keys removed",
  provider_set: "Providers saved",
  provider_remove: "Providers removed",
  provider_pull: "Models downloaded",
  role_save: "Roles saved",
  role_delete: "Roles deleted",
  spawn_ask: "Asking before helpers start turned on",
  spawn_unasked: "Asking before helpers start turned off",
  spawn_allow: "Helpers allowed",
  spawn_refuse: "Helpers refused",
  "run save": "Run configurations saved",
  "run delete": "Run configurations deleted",
  "run start": "Runs started",
  "tests start": "Tests started",
  "tests start with coverage": "Tests started with coverage",
  "debug start": "Debugging started",
  "debug stop": "Debugging stopped",
  "debug set variable": "Variables set while debugging",
  "debug breakpoints": "Breakpoints set",
};

// The name of each kind of action, as the host groups them.
const groupNames: Record<AuditGroupName, string> = {
  devices: "Devices",
  account: "Account",
  flockdeck: "Flockdeck",
  git: "Git",
  "keys and providers": "Keys and providers",
  "roles and helpers": "Roles and helpers",
  "runs and debugging": "Runs and debugging",
};

/** The audit log's filters: every event, then each action under its kind, in the host's order. */
export const actions: SelectOption[] = [
  { value: "", label: "All events" },
  ...AuditGroups.flatMap((g) => g.actions.map((a) => ({ value: a, label: filterNames[a], group: groupNames[g.name] }))),
];

export function whatText(e: AuditEntry): string {
  const t = e.target;
  // Typed by the host's list, so every action it writes is said in words.
  const said: Record<AuditAction, string> = {
    pair_link: "Made a pairing link",
    pair: `Paired ${t}`,
    email_pairing: `Turned pairing by email ${e.outcome === "on" ? "on" : "off"}`,
    verify: `Verified ${t}`,
    confirm: `Confirmed ${t}`,
    role: `Set ${t} to ${e.outcome === "owner" ? "Owner" : "Watch"}`,
    revoke: `Revoked ${t}`,
    connect: `${t} connected`,
    refused: `Refused: ${t}`,
    expire: `${t} expired`,
    enable: "Turned remote access on",
    disable: "Turned remote access off",
    "remote on": `Turned remote access on (${t})`,
    "remote off": "Turned remote access off",
    "billing link": "Asked for a link to billing",
    "join code": "Made a join code for another desktop",
    "remove desktop": `Removed ${t} from the account`,
    "delete account": "Deleted the account",
    update: `Updated Flockdeck to ${versionName(t)}`,
    restart: "Restarted Flockdeck",
    quit: "Quit Flockdeck",
    autostart_on: "Turned on starting Flockdeck at sign-in",
    autostart_off: "Turned off starting Flockdeck at sign-in",
    merge: t.replace(/^([0-9a-f]{7})[0-9a-f]* into (.*)$/, "Merged commit $1 into $2"),
    checks_allow: `Allowed the checks of ${t.split(/[\/]/).pop()}`,
    "delete branch": `Deleted the branch ${t}`,
    "discard branch": `Discarded the work on ${t}`,
    "discard detached tree": `Discarded the worktree ${t}`,
    "discard uncommitted work": `Kept the uncommitted work of ${t} before discarding it`,
    key_set: `Saved the API key ${t}`,
    key_remove: `Removed the API key ${t}`,
    provider_set: `Saved the provider ${t}`,
    provider_remove: `Removed the provider ${t}`,
    provider_pull: `Downloaded the model of ${t}`,
    role_save: `Saved the role ${t}`,
    role_delete: `Deleted the role ${t}`,
    spawn_ask: `Turned on asking before helpers start in ${t}`,
    spawn_unasked: `Turned off asking before helpers start in ${t}`,
    spawn_allow: "Allowed a helper to start",
    spawn_refuse: "Refused a helper",
    "run save": `Saved the run configuration ${t}`,
    "run delete": `Deleted the run configuration ${t}`,
    "run start": `Ran ${t}`,
    "tests start": `Ran the tests ${t}`,
    "tests start with coverage": `Ran the tests ${t} with coverage`,
    "debug start": `Started debugging ${t}`,
    "debug stop": `Stopped debugging ${t}`,
    "debug set variable": `Set the variable ${t} while debugging`,
    "debug breakpoints": `Set breakpoints in ${t}`,
  };
  // A line from an older host can hold an action this page has no words for.
  const text = (said[e.action as AuditAction] ?? `${e.action} ${t}`).trim();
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
