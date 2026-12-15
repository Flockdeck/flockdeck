// The local history as the window shows it: who wrote a version, when, and
// the texts to compare.
import type { HistoryAuthor, HistoryEntry } from "../../../proto/ts/proto.ts";
import { asText, type FileRef } from "../files/buffers.ts";
import { clock, day } from "../app/time.ts";
import { HostError, readAll, type Transport } from "../net/transport.ts";

export function authorLabel(by: HistoryAuthor): string {
  switch (by.kind) {
    case "you":
      return "You";
    case "session":
      return by.name || "A session";
    case "git":
      return "Git";
    default:
      return "Changed on disk";
  }
}

/** When a version was kept: the time today, else the day and time. */
export function whenLabel(at: string, now = new Date()): string {
  const d = new Date(at);
  return d.toDateString() === now.toDateString() ? clock(d) : `${day(d)}, ${clock(d)}`;
}

export const entryLabel = (e: HistoryEntry, now?: Date) => `${whenLabel(e.at, now)} · ${authorLabel(e.by)}${e.restored ? " (restored)" : ""}`;

/** A kept version's text. */
export async function readVersion(transport: Transport, ref: FileRef, id: string): Promise<string> {
  const r = await transport.call("history.read", { ...ref, id });
  return asText(await readAll(transport.stream(r.stream), r.size)) ?? "";
}

/** The file as it is now: empty when it is gone. */
export const readNow = async (transport: Transport, ref: FileRef): Promise<string> => (await readIfThere(transport, ref)) ?? "";

/** The file's text now, or undefined when there is no such file. */
export async function readIfThere(transport: Transport, ref: FileRef): Promise<string | undefined> {
  try {
    const r = await transport.call("files.read", ref);
    return asText(await readAll(transport.stream(r.stream), r.size)) ?? "";
  } catch (e) {
    if (e instanceof HostError && e.code === "not_found") return undefined;
    throw e;
  }
}
