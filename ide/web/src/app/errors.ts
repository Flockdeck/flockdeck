import type { ConnectionState, HostError } from "../net/transport.ts";
import { ownerOnly } from "../devices/model.ts";

/** A call failed because the host is gone. The disconnected dialog says so, so nothing else should. */
export const saidByDialog = (err: HostError, conn: ConnectionState): boolean => err.code === "unavailable" && conn.status !== "connected";

/**
 * A failed call as the person reads it, the same in a notification and under
 * a button. A refusal and a fault on the host say what happened, since their
 * own messages are written for logs; any other error shows its message.
 */
export function errorText(e: unknown, machine: string): string {
  const { code, message, detail } = e as Partial<HostError> & Error;
  if (code === "forbidden") return ownerOnly;
  if (code === "internal") return `Something went wrong on ${machine}${detail ? ` (${detail})` : ""}`;
  return message;
}
