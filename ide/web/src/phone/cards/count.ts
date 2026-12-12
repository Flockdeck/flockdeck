// How many cards a session has open: for the sessions list and the terminal,
// apart from the cards' own code.
import type { PendingRequest } from "../../../../proto/ts/proto.ts";

export const openCount = (requests: readonly PendingRequest[], sessionId: string): number =>
  requests.filter((r) => r.sessionId === sessionId && r.outcome === "open").length;
