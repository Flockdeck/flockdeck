import type { ConnectionState, HostError } from "../net/transport.ts";
import type { Reason } from "../../../proto/ts/proto.ts";
import { ownerOnly } from "../devices/owneronly.ts";
import { capital } from "./text.ts";

/** How a host older than minor 18, which sends no reason, refuses what only a window on the machine may do. */
const atMachineBefore18 = "this can only be done on this computer";

/**
 * Whether e is a refusal of this reason. A host of minor 18 on says the
 * reason; an older one is known by its words, which before is given.
 */
export function refusedFor(e: unknown, reason: Reason, before: (code: string | undefined, message: string) => boolean): boolean {
  const { code, message, reason: said } = e as Partial<HostError> & Error;
  return said !== undefined ? said === reason : before(code, message ?? "");
}

/** A call failed because the host is gone. The disconnected dialog says so, so nothing else should. */
export const saidByDialog = (err: HostError, conn: ConnectionState): boolean => err.code === "unavailable" && conn.status !== "connected";

/**
 * A failed call as the person reads it, the same in a notification and under
 * a button. A Watch device's refusal and a fault on the host say what
 * happened and what to do, since their own messages are written for logs; any other error,
 * another refusal among them ("this can only be done on this computer"),
 * shows its message as a sentence.
 */
export function errorText(e: unknown, machine: string): string {
  const { code, message, detail } = e as Partial<HostError> & Error;
  // A host older than minor 18 words every refusal of a Watch device's role with "watch".
  if (refusedFor(e, "watch_only", (c, m) => c === "forbidden" && /\bwatch/i.test(m))) return ownerOnly;
  // The host logged what failed under the id in detail; the log is where to look.
  if (code === "internal")
    return `Something went wrong on ${machine}. Try again. If it happens again, the Flockdeck log, under Settings, Help and logs, ${detail ? `has error ${detail}` : "says what failed"}`;
  // From another device, "the machine" could be the person's own: it is named.
  if (refusedFor(e, "at_machine", (c, m) => c === "forbidden" && m === atMachineBefore18)) return `Only a window on ${machine} itself can do this`;
  // An error of the window's own is already worded for the person.
  return code ? hostSentence(message ?? "") : message;
}

/**
 * A host message as the window shows it. The host writes most of them as
 * log lines ("that session is gone") and a few as sentences; each is shown
 * the same way: a capital first, and no full stop, which the place it is
 * shown in adds where it needs one.
 */
export const hostSentence = (message: string): string => capital(message.trim().replace(/\.$/, ""));

/**
 * An error as errorText says it, with the output the host sent under it: git's
 * or a program's. A git error's message is "git <command>: " and the first
 * lines of its output, so a line the message already holds is not repeated.
 * A fault's detail is the id in the log, which errorText already names.
 */
export function withDetail(e: unknown, machine: string): string {
  const { code, message, detail } = e as Partial<HostError> & Error;
  const said = code === "git" ? message : errorText(e, machine);
  if (!detail || code === "internal") return said;
  const lines = new Set(message.split("\n").flatMap((l) => [l.trim(), l.replace(/^git [^:]*: /, "").trim()]));
  return [said, ...detail.split("\n").filter((l) => !lines.has(l.trim()))].join("\n");
}

// What the machine refuses for what is there, which it would refuse again:
// its message says what to change first.
const refusals = new Set(["unauthorized", "forbidden", "conflict", "not_found", "invalid", "too_large"]);

/** Whether e says the project folder is in no git repository. Older hosts say so only in words. */
export const isNotRepo = (e: unknown): boolean => refusedFor(e, "not_repo", (c, m) => c === "not_found" && /not a git/i.test(m));

/**
 * What kind of failure e is: again, which reading again could mend (it timed
 * out, the link dropped, the machine was busy); notRepo, a folder with no git;
 * or refused, which the machine would refuse again.
 */
export type FailKind = "again" | "refused" | "notRepo";
export const failKind = (e: unknown): FailKind => (isNotRepo(e) ? "notRepo" : refusals.has((e as { code?: string }).code ?? "") ? "refused" : "again");
