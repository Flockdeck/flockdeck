// A host terminal on screen, drawn by xterm.js.
import { useEffect, useRef, useState } from "preact/hooks";
import "@xterm/xterm/css/xterm.css";
import { Placeholder } from "../controls/index.ts";
import { useApp, useAppPick, useEpoch } from "../app/ctx.ts";
import { Loading, useMenu } from "../app/bits.tsx";
import { terminalItems } from "./menu.ts";
import { terminal } from "./terminals.ts";

export function TerminalView(p: { id: string; kind: "claude" | "shell" }) {
  const app = useApp();
  const menu = useMenu();
  const { conn, everConnected } = useAppPick("conn", "everConnected");
  const box = useRef<HTMLDivElement>(null);
  const [error, setError] = useState<string>();
  const [ready, setReady] = useState(false);
  const epoch = useEpoch(conn);

  useEffect(() => {
    if (!everConnected) return;
    const t = terminal(app, p.id, p.kind);
    setReady(false);
    const off = t.onError(setError);
    const offReady = t.onReady(() => setReady(true));
    const unmount = t.mount(box.current!);
    return () => {
      off();
      offReady();
      unmount();
    };
  }, [p.id, epoch, everConnected]);

  return (
    <div class={"term term-" + p.kind} data-terminal={p.id} onContextMenu={(e) => everConnected && menu.open(e, terminalItems(app, terminal(app, p.id, p.kind)))}>
      {error && <Placeholder>{error}</Placeholder>}
      {!ready && !error && <Loading text={p.kind === "claude" ? "Loading terminal..." : "Starting shell..."} />}
      <div class="term-box" ref={box} />
      {menu.node}
    </div>
  );
}
