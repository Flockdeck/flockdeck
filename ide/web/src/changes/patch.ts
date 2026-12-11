// Patches: the changes to some files copied as text git apply takes, and a
// patch from the clipboard or a file applied to the working tree.
import type { Transport } from "../net/transport.ts";
import type { Store } from "../app/store.ts";
import type { State } from "../app/controller.ts";
import { copyOrSay } from "../app/bits.tsx";
import { readClipboard, readWorking } from "../compare/model.ts";
import { visible } from "../app/text.ts";

/** What patches need from the window. */
export interface PatchWindow {
  readonly transport: Transport;
  readonly store: Store<Pick<State, "dialog">>;
  say(text: string): void;
  refreshStatus(): Promise<void>;
}

type Base = { projectId: string; checkout: string };

/** Copies the changes to paths since the last commit as a patch. */
export async function copyPatch(w: PatchWindow, base: Base, paths: string[]): Promise<void> {
  const p = await w.transport.call("vcs.patch", { ...base, paths });
  if (p.truncated) throw new Error("The patch is too large to copy.");
  if (p.binary) throw new Error("A binary file's changes cannot be copied as a patch.");
  if (p.diff === "") throw new Error("There are no changes to copy.");
  if (await copyOrSay(p.diff, w.say.bind(w))) w.say(`Copied the patch of ${paths.length === 1 ? visible(paths[0]!) : `${paths.length} files`}.`);
}

/** Checks text as a patch, then asks before applying it, naming the files it changes. */
export async function applyPatch(w: PatchWindow, base: Base, patch: string, from: string): Promise<void> {
  const checked = await w.transport.call("vcs.applyPatch", { ...base, patch, check: true });
  const names = checked.files.slice(0, 10).map(visible).join(", ") + (checked.files.length > 10 ? `, and ${checked.files.length - 10} more` : "");
  w.store.set({
    dialog: {
      kind: "confirm",
      title: `Apply the patch from ${from}?`,
      text: `It changes ${names}. Local history keeps each file as it is now.`,
      action: "Apply",
      busy: "Applying...",
      run: async () => {
        await w.transport.call("vcs.applyPatch", { ...base, patch });
        w.say("Applied the patch.");
        await w.refreshStatus();
      },
    },
  });
}

/** applyPatch with the clipboard's text. */
export async function applyClipboardPatch(w: PatchWindow, base: Base, read = () => navigator.clipboard.readText()): Promise<void> {
  return applyPatch(w, base, await readClipboard(read), "the clipboard");
}

/** applyPatch with a file of the checkout. */
export async function applyFilePatch(w: PatchWindow, base: Base, path: string): Promise<void> {
  const side = await readWorking(w.transport, { ...base, path });
  if (side.kind !== "text") throw new Error(`${visible(path)} is not a text file.`);
  return applyPatch(w, base, side.text, visible(path));
}
