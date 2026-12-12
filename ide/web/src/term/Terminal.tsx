// A host terminal on screen, drawn by xterm.js.
import { useEffect, useRef, useState } from "preact/hooks";
import "@xterm/xterm/css/xterm.css";
import { Placeholder } from "../controls/index.ts";
import { useApp, useAppPick, useEpoch } from "../app/ctx.ts";
import { Loading, useMenu } from "../app/bits.tsx";
import { terminalItems } from "./menu.ts";
import { terminal } from "./terminals.ts";
import { sizedElsewhereText } from "./fit.ts";
import { Latest } from "./Latest.tsx";
import type { Held } from "./held.ts";

export function TerminalView(p: { id: string; kind: "claude" | "shell" }) {
  const app = useApp();
  const menu = useMenu();
  const { conn, everConnected } = useAppPick("conn", "everConnected");
  const box = useRef<HTMLDivElement>(null);
  const [error, setError] = useState<string>();
  const [ready, setReady] = useState(false);
  const [elsewhere, setElsewhere] = useState(false);
  const [held, setHeld] = useState<Held>();
  const epoch = useEpoch(conn);

  useEffect(() => {
    if (!everConnected) return;
    const t = terminal(app, p.id, p.kind);
    setHeld(t);
    setReady(false);
    const off = t.onError(setError);
    const offReady = t.onReady(() => setReady(true));
    const offSized = t.onSizedElsewhere(setElsewhere);
    const unmount = t.mount(box.current!);
    return () => {
      off();
      offReady();
      offSized();
      unmount();
    };
  }, [p.id, epoch, everConnected]);

  return (
    <div class={"term term-" + p.kind} data-terminal={p.id} onContextMenu={(e) => everConnected && menu.open(e, terminalItems(app, terminal(app, p.id, p.kind), () => app.store.set({ command: { chip: "Everything", find: true, term: p.id } })))}>
      {error && <Placeholder>{error}</Placeholder>}
      {!ready && !error && <Loading text={p.kind === "claude" ? "Loading terminal..." : "Starting shell..."} />}
      <div class="term-box" ref={box} />
      {held && <Latest term={held.term} />}
      {elsewhere && <p class="term-sized muted">{sizedElsewhereText(!app.readOnly)}</p>}
      {menu.node}
    </div>
  );
}
