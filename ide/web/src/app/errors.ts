import type { ConnectionState, HostError } from "../net/transport.ts";
import { ownerOnly } from "../devices/model.ts";
import { capital } from "./text.ts";

/** A call failed because the host is gone. The disconnected dialog says so, so nothing else should. */
export const saidByDialog = (err: HostError, conn: ConnectionState): boolean => err.code === "unavailable" && conn.status !== "connected";

/**
 * A failed call as the person reads it, the same in a notification and under
 * a button. A Watch device's refusal and a fault on the host say what
 * happened, since their own messages are written for logs; any other error,
 * another refusal among them ("this can only be done on this computer"),
 * shows its message.
 */
export function errorText(e: unknown, machine: string): string {
  const { code, message, detail } = e as Partial<HostError> & Error;
  // The host words every refusal of a Watch device's role with "watch".
  if (code === "forbidden" && /\bwatch/i.test(message ?? "")) return ownerOnly;
  if (code === "forbidden") return capital(message ?? "");
  if (code === "internal") return `Something went wrong on ${machine}${detail ? ` (${detail})` : ""}`;
  return message;
}
