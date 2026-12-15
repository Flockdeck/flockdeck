// Choosing a folder to open as a project. The desktop app has the system's
// own dialog; anywhere else the host lists its folders (files.browse).
import type { Post } from "../app/desktopPost.ts";

/** What the page posts to the desktop app, which answers with a flockdeck:folder event. */
export const chooseFolderMessage = "flockdeck:chooseFolder";

/** The desktop app's answer: the folder chosen, none when cancelled, or why the dialog could not open. */
export type NativeChoice = { path?: string; error?: string };

/** Opens the desktop app's folder dialog and waits for its answer. */
export function chooseNativeFolder(post: Post, target: EventTarget = globalThis): Promise<NativeChoice> {
  return new Promise((resolve) => {
    target.addEventListener("flockdeck:folder", (e) => resolve((e as CustomEvent<NativeChoice>).detail ?? {}), { once: true });
    post(chooseFolderMessage);
  });
}
