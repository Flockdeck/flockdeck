// The commit messages a project has used, newest first, for the commit box to offer again.
import { readStrings, type Storage } from "../app/storage.ts";

/** How many messages are kept for each project. */
export const keptMessages = 20;

const key = (projectId: string) => "flockdeck.commitMessages." + projectId;

/** The longest message kept: longer ones are not offered again. */
export const maxKeptMessage = 10_000;

/** The messages kept for a project: at most keptMessages, each up to maxKeptMessage, whatever storage holds. */
export const recentMessages = (storage: Storage, projectId: string): string[] =>
  readStrings(storage, key(projectId))
    .filter((m) => m.trim() && m.length <= maxKeptMessage)
    .slice(0, keptMessages);

/** Puts message first, once, and drops the oldest past keptMessages. */
export function rememberMessage(storage: Storage, projectId: string, message: string): void {
  const m = message.trim();
  if (!m || m.length > maxKeptMessage) return;
  const kept = [m, ...recentMessages(storage, projectId).filter((x) => x !== m)].slice(0, keptMessages);
  storage.setItem(key(projectId), JSON.stringify(kept));
}

/**
 * The messages as a menu lists them, by first line, newest first. Of two with
 * the same first line, only the newer is offered: a menu cannot tell them apart.
 */
export function recentByFirstLine(messages: readonly string[]): [string, string][] {
  const seen = new Map<string, string>();
  for (const m of messages) {
    const first = m.split("\n", 1)[0]!;
    if (!seen.has(first)) seen.set(first, m);
  }
  return [...seen];
}
