// What makes a comparison of the working tree old: a change on disk in its
// checkout, under the paths it shows when it names them.
import type { Transport } from "../net/transport.ts";

// One of two paths is in the other: a file under a folder shown, or a folder
// moved with a shown file in it. "" is the checkout's top.
const within = (a: string, b: string) => a === b || a === "" || b === "" || b.startsWith(a + "/") || a.startsWith(b + "/");

/** Calls again for a change to the checkout's files: only to those of paths, when given. */
export function onFilesChanged(transport: Pick<Transport, "on">, projectId: string | undefined, checkout: string, again: () => void, paths?: string[]): () => void {
  const under = (changed: string) => !paths || paths.some((p) => within(p, changed));
  return transport.on("files.changed", (e) => e.projectId === projectId && (e.checkout ?? "") === checkout && e.paths.some(under) && again());
}
