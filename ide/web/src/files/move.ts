// Moving and copying files and folders in the file tree. A move asks the
// language servers for the edits it needs, such as imports, and shows them
// first as a rename's are shown; the edits are saved, so local history keeps
// each file's version before, then the move is made. The host keeps every
// file moved or copied in local history too.
import type { LSPAction } from "../../../proto/ts/proto.ts";
import type { Controller } from "../app/controller.ts";
import { plural, visible } from "../app/text.ts";
import { errorText } from "../app/errors.ts";
import type { FileRef } from "./buffers.ts";
import { nameError } from "./ops.ts";
import { baseOf, dirOf, join } from "./paths.ts";
import { within } from "./paths.ts";

export type Place = Omit<FileRef, "path">;

export type MoveWindow = Pick<Controller, "transport" | "desk" | "buffers" | "store" | "pathMoved" | "say" | "machine">;

/**
 * Asks for a new name for a file, then moves it in its folder as the file
 * tree does, and calls moved. A refusal stays in the dialog.
 */
export function askRenameFile(w: MoveWindow, place: Place, path: string, moved: () => void = () => undefined): void {
  // not shown: the name as typed; the title shows it through visible()
  const name = baseOf(path);
  w.store.set({
    dialog: {
      kind: "rename",
      title: `Rename ${visible(name)}`,
      value: name,
      label: "File name",
      run: async (to) => {
        if (to === name) return;
        const problem = nameError(to, []);
        if (problem) throw new Error(problem);
        await moveEntry(w, place, path, join(dirOf(path), to), moved);
      },
    },
  });
}

/** The files under path, in the checkout, with edits not saved yet. */
export const unsavedUnder = (w: Pick<Controller, "buffers">, checkout: string, path: string) =>
  w.buffers.dirty().filter((b) => b.ref.checkout === checkout && within(b.ref.path, path));

/**
 * Moves from to to, with the language servers' edits for it when they have
 * any: shown first, then saved, then the move. moved is called once it is
 * made. Refused at once while a file being moved has unsaved edits.
 */
export async function moveEntry(w: MoveWindow, place: Place, from: string, to: string, moved: () => void): Promise<void> {
  if (unsavedUnder(w, place.checkout, from).length > 0) throw new Error("Save the unsaved changes first");
  const go = async () => {
    await w.transport.call("files.rename", { ...place, path: from, to });
    w.pathMoved(place.checkout, from, to);
    moved();
    // The servers read the files again anyway; this only tells them sooner.
    void w.desk.lsp.moved(place, from, to).catch(() => undefined);
  };
  const ref = { ...place, path: from };
  let action: LSPAction;
  let files;
  try {
    action = await w.desk.lsp.willMove(place, from, to);
    if (action.files.length === 0) return await go();
    files = await w.desk.lsp.preview(ref, action);
  } catch (e) {
    w.store.set({
      dialog: {
        kind: "confirm",
        title: `Move ${from}?`,
        text: `The imports and other references cannot be updated. ${errorText(e, w.machine)}. Move it without updating them?`,
        action: "Move",
        busy: "Moving...",
        run: go,
      },
    });
    return;
  }
  w.store.set({
    dialog: {
      kind: "edits",
      title: action.title,
      files,
      action: "Move",
      run: async () => {
        const left = await w.desk.lsp.applyAndSave(ref, action);
        // A moved file whose edit could not be saved would leave it behind.
        if (left.some((p) => within(p, from))) throw new Error(`${left.join(", ")} could not be saved, so nothing was moved`);
        await go();
        const n = action.files.length;
        w.say(left.length ? `Moved, and updated ${plural(n, "file")}. Left unsaved: ${left.join(", ")}.` : `Moved, and updated and saved ${plural(n, "file")}.`);
      },
    },
  });
}
