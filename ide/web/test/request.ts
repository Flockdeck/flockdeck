// A permission request as the host sends it, open and in session s1, with
// whatever a test needs different.
import type { PendingRequest } from "../../proto/ts/proto.ts";

export const request = (extra: Partial<PendingRequest>): PendingRequest => ({
  id: "r1", sessionId: "s1", kind: "permission", toolName: "Bash", toolInput: {}, openedAt: "2026-12-05T10:00:00Z", outcome: "open", ...extra,
});
