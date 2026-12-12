// What's new: the notes of the release the host runs, offered once on each
// device after an update.
import type { Storage } from "../app/storage.ts";

/** Which release's notes this device has been offered: the port to where it is kept. */
export interface Seen {
  last(): string | undefined;
  mark(version: string): void;
}

const seenKey = "flockdeck.whatsNew";

/** Seen kept in the device's own storage. */
export const storedSeen = (storage: Storage): Seen => ({
  last: () => storage.getItem(seenKey) ?? undefined,
  mark: (version) => storage.setItem(seenKey, version),
});

const release = /^\d+\.\d+\.\d+$/;

/**
 * Whether to offer the notes of version, which the host runs. Each release
 * is offered once, and a device's first use of Flockdeck offers none: it
 * only notes the release. usedBefore says the device used Flockdeck before
 * it kept Seen. A development build has no release, so nothing is offered.
 */
export function offer(seen: Seen, version: string, usedBefore: boolean): boolean {
  if (!release.test(version)) return false;
  const last = seen.last();
  if (last === version) return false;
  seen.mark(version);
  return last !== undefined || usedBefore;
}
