// The dialogs and the notice, loaded after a window's first screen, which
// shows neither. Each is drawn only while there is one to show, and its code is
// fetched once the window is up, so the first one shows at once.
import type { ComponentChildren } from "preact";
import { useEffect } from "preact/hooks";
import { useAppPick } from "./ctx.ts";
import { lazy } from "./lazy.tsx";
import type { ToastProps } from "./Overlays.tsx";
import { ToastWords } from "./toastWords.tsx";

const overlays = () => import("./Overlays.tsx");

/** How long after the window is up the code is fetched, in milliseconds. */
const fetchAfter = 2000;

const Dialogs = lazy(() => overlays().then((m) => m.Dialogs), "");
const Toast = lazy<ToastProps>(() => overlays().then((m) => m.Toast), "");

/** The dialog open, if any. */
export function LateDialogs() {
  return (
    <Shown kind="dialog">
      <Dialogs />
    </Shown>
  );
}

/**
 * The notice, if any, with the region its words are read from, which is on the
 * page before the notice is: a screen reader may not read a region that
 * arrives with its words.
 */
export function Notice(p: ToastProps) {
  return (
    <>
      <ToastWords />
      <Shown kind="toast">
        <Toast {...p} />
      </Shown>
    </>
  );
}

function Shown(p: { kind: "dialog" | "toast"; children: ComponentChildren }) {
  const shown = !!useAppPick(p.kind)[p.kind];
  useEffect(() => {
    const idle = setTimeout(() => void overlays().catch(() => {}), fetchAfter);
    return () => clearTimeout(idle);
  }, []);
  return shown ? <>{p.children}</> : null;
}
