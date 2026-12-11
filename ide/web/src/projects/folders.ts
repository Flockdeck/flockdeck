// Choosing a folder to open as a project. The desktop app has the system's
// own dialog; anywhere else the host lists its folders (files.browse).
import { inDesktopWindow } from "../devices/model.ts";

/** What the page posts to the desktop app, which answers with a flockdeck:folder event. */
export const chooseFolderMessage = "flockdeck:chooseFolder";

type Post = (message: string) => void;

interface Bridges {
  location?: { search: string };
  chrome?: { webview?: { postMessage?: Post } };
  webkit?: { messageHandlers?: { external?: { postMessage?: Post } } };
}

/** How to reach the desktop app's folder dialog, or undefined outside its window. */
export function desktopPost(w: Bridges = globalThis as Bridges): Post | undefined {
  if (!inDesktopWindow(w.location?.search)) return undefined;
  const edge = w.chrome?.webview;
  if (edge?.postMessage) return (m) => edge.postMessage!(m);
  const webkit = w.webkit?.messageHandlers?.external;
  if (webkit?.postMessage) return (m) => webkit.postMessage!(m);
  return undefined;
}

/** The desktop app's answer: the folder chosen, none when cancelled, or why the dialog could not open. */
export type NativeChoice = { path?: string; error?: string };

/** Opens the desktop app's folder dialog and waits for its answer. */
export function chooseNativeFolder(post: Post, target: EventTarget = globalThis): Promise<NativeChoice> {
  return new Promise((resolve) => {
    target.addEventListener("flockdeck:folder", (e) => resolve((e as CustomEvent<NativeChoice>).detail ?? {}), { once: true });
    post(chooseFolderMessage);
  });
}
