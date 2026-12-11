// The commit messages a project has used, newest first, for the commit box to offer again.
import { readStrings, type Storage } from "../app/storage.ts";

/** How many messages are kept for each project. */
export const keptMessages = 20;

const key = (projectId: string) => "flockdeck.commitMessages." + projectId;

export const recentMessages = (storage: Storage, projectId: string): string[] => readStrings(storage, key(projectId));

/** Puts message first, once, and drops the oldest past keptMessages. */
export function rememberMessage(storage: Storage, projectId: string, message: string): void {
  const m = message.trim();
  if (!m) return;
  const kept = [m, ...recentMessages(storage, projectId).filter((x) => x !== m)].slice(0, keptMessages);
  storage.setItem(key(projectId), JSON.stringify(kept));
}
