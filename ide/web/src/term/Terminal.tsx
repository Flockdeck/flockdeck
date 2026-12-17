// A host terminal on screen, drawn by xterm.js.
import { useEffect, useId, useRef, useState } from "preact/hooks";
import "@xterm/xterm/css/xterm.css";
import { Placeholder } from "../controls/index.ts";
import { isMac, useApp, useAppPick, useEpoch } from "../app/ctx.ts";
import { Loading, useMenu } from "../app/bits.tsx";
import { terminalItems } from "./menu.ts";
import { terminal } from "./terminals.ts";
import { SizedElsewhere } from "./SizedElsewhere.tsx";
import { Latest } from "./Latest.tsx";
import type { Held } from "./held.ts";
import { Ended } from "./Ended.tsx";

/** The name a terminal's input is read by: what it is the terminal of, or else plainly a terminal. */
export const inputName = (name: string | undefined) => (name ? `${name}, terminal input` : "Terminal input");

/**
 * What a screen reader says on a terminal's input: how the keyboard leaves it, as it takes Tab for itself, and
 * without screen reader mode, where to have its output read.
 */
export const terminalKeysText = (reader: boolean) =>
  `Tab goes to the terminal. F6 moves to the next part of the window. ${isMac() ? "Cmd+F" : "Ctrl+Shift+F"} finds in its output.` +
  (reader ? "" : " To have its output read, turn on Screen reader mode in Settings, Terminal.");

/** name: what the terminal is of, such as its session, which a screen reader says on its input. */
export function TerminalView(p: { id: string; kind: "claude" | "shell"; name?: string }) {
  const app = useApp();
  const menu = useMenu();
  const { conn, everConnected, screenReader } = useAppPick("conn", "everConnected", "screenReader");
  const box = useRef<HTMLDivElement>(null);
  const [error, setError] = useState<string>();
  const [ready, setReady] = useState(false);
  const [elsewhere, setElsewhere] = useState(false);
  const [ended, setEnded] = useState(false);
  const [held, setHeld] = useState<Held>();
  const epoch = useEpoch(conn);

  useEffect(() => {
    if (!everConnected) return;
    const t = terminal(app, p.id, p.kind);
    setHeld(t);
    setReady(false);
    setEnded(false);
    const off = t.onError(setError);
    const offEnded = t.onEnded(() => setEnded(true));
    const offReady = t.onReady(() => setReady(true));
    const offSized = t.onSizedElsewhere(setElsewhere);
    const unmount = t.mount(box.current!);
    return () => {
      off();
      offReady();
      offSized();
      offEnded();
      unmount();
    };
  }, [p.id, epoch, everConnected]);
  const keys = useId();
  // Several sessions' terminals are told apart by name, and a rename is read too.
  useEffect(() => {
    held?.term.textarea?.setAttribute("aria-label", inputName(p.name));
    held?.term.textarea?.setAttribute("aria-describedby", keys);
  }, [held, ready, p.name]);

  return (
    <div class={"term term-" + p.kind} data-terminal={p.id} onContextMenu={(e) => everConnected && menu.open(e, terminalItems(app, terminal(app, p.id, p.kind), () => app.store.set({ command: { chip: "Everything", find: true, term: p.id } })))}>
      {error && <Placeholder>{error}</Placeholder>}
      {!ready && !error && <Loading text={p.kind === "claude" ? "Loading terminal..." : "Starting shell..."} />}
      <div class="term-box" ref={box} />
      <span class="sr" id={keys}>
        {terminalKeysText(screenReader)}
      </span>
      {held && <Latest term={held.term} />}
      {elsewhere && <SizedElsewhere held={held} canType={!app.readOnly} />}
      {ended && <Ended id={p.id} />}
      {menu.node}
    </div>
  );
}
