import type { ConnectionState, HostError } from "../net/transport.ts";
import { ownerOnly } from "../devices/owneronly.ts";
import { capital } from "./text.ts";

/** How the host refuses what only a window on its own computer may do (api.ErrAtThisComputer). */
const atThisComputer = "this can only be done on this computer";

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
  // The host words every refusal of a Watch device's role with "watch".
  if (code === "forbidden" && /\bwatch/i.test(message ?? "")) return ownerOnly;
  // The host logged what failed under the id in detail; the log is where to look.
  if (code === "internal")
    return `Something went wrong on ${machine}. Try again. If it happens again, the Flockdeck log, under Settings, Help and logs, ${detail ? `has error ${detail}` : "says what failed"}`;
  // The host's "this computer" is itself: from another device, the person's own is meant.
  if (code === "forbidden" && message === atThisComputer) return `Only a window on ${machine} itself can do this`;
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
