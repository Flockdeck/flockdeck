// What the sessions have cost together, apart from the rest of what the window
// says of usage (model.ts), which the phone's first screen does not need.
import type { Usage } from "../../../proto/ts/proto.ts";

export const totalCost = (u: Usage | undefined) => u?.sessions.reduce((sum, s) => sum + (s.costUsd ?? 0), 0) ?? 0;
