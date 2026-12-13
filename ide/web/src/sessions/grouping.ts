// How the Sessions list groups its sessions, kept in this window: the list
// draws its groups by it, and Next session goes through them in its order.
import type { Storage } from "../app/storage.ts";
import type { Grouping } from "./model.ts";

const groupingKey = "flockdeck.sessionsGrouping";

export const readGrouping = (storage: Pick<Storage, "getItem">): Grouping => (storage.getItem(groupingKey) === "state" ? "state" : "project");

export const keepGrouping = (storage: Pick<Storage, "setItem">, g: Grouping): void => storage.setItem(groupingKey, g);
