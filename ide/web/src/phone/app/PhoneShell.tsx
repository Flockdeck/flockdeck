// The phone companion (under 700 px): a header, one screen and five tabs. It
// runs on the same controller as the desktop window.
import type { ComponentChildren } from "preact";
import { useContext, useEffect, useMemo, useRef, useState } from "preact/hooks";
import "./phone.css";
import "@xterm/xterm/css/xterm.css";
import "../sessions/sessions.css";
import "../term/term.css";
import "../start/start.css";
import "../files/files.css";
import "../review/review.css";
import { useApp, useAppState } from "../../app/ctx.ts";
import { Cutover } from "../../app/Cutover.tsx";
import { Dialogs, Toast } from "../../app/Overlays.tsx";
import { SpawnAsk } from "../../team/SpawnAsk.tsx";
import { useStore, type Store } from "../../app/store.ts";
import { Button } from "../../controls/index.ts";
import { Logo } from "../../controls/Icon.tsx";
import { checkoutName } from "../../sessions/model.ts";
import { RemoteContext, ViewOnly } from "../../devices/Remote.tsx";
import { More } from "../more/More.tsx";
import { Roster } from "../sessions/Roster.tsx";
import { PhoneTerminal } from "../term/PhoneTerminal.tsx";
import { Start } from "../start/Start.tsx";
import { File } from "../files/File.tsx";
import { Search } from "../files/Search.tsx";
import { Review } from "../review/Review.tsx";
import { Cards } from "../cards/Cards.tsx";
import { openCount } from "../cards/model.ts";
import { createNav, tabs, tabNames, type Nav } from "./nav.ts";
import { Connecting, Unreachable } from "./Offline.tsx";

export interface PhoneProps {
  /** Leaves the companion for the desktop client. */
  onFullIde: () => void;
}

export function PhoneShell({ onFullIde }: PhoneProps) {
  const app = useApp();
  const { conn, everConnected, sessions, toast, projectId, requests, status } = useAppState();
  const nav = useMemo(createNav, []);
  const { tab, screen } = useStore(nav);

  useEffect(() => {
    const onResize = () => app.resize(innerWidth);
    const onLeave = (e: BeforeUnloadEvent) => {
      if (app.buffers.dirty().length > 0) e.preventDefault();
    };
    addEventListener("resize", onResize);
    addEventListener("beforeunload", onLeave);
    return () => {
      removeEventListener("resize", onResize);
      removeEventListener("beforeunload", onLeave);
    };
  }, []);

  const open = screen?.kind === "session" ? sessions?.find((s) => s.id === screen.sessionId) : undefined;
  // A session's project is the one Review and Files then show.
  const openSession = (sessionId: string) => {
    const s = app.state.sessions?.find((x) => x.id === sessionId);
    if (!s) return;
    // A session that is asking opens on its cards.
    const show = () => nav.set({ tab: "sessions", screen: { kind: "session", sessionId, cards: openCount(app.state.requests, sessionId) > 0 } });
    if (app.state.projects?.some((x) => x.id === s.projectId)) app.switchProject(s.projectId, show);
    else show();
  };
  // One that ended leaves the list, and its screen goes with it.
  useEffect(() => {
    if (screen?.kind === "session" && sessions && !open) nav.set({ screen: undefined });
  }, [screen, sessions, open]);
  // No notice about the session being looked at.
  useEffect(() => {
    if (open && toast?.sessionId === open.id) app.store.set({ toast: undefined });
  }, [toast, open?.id]);

  useEffect(() => {
    app.onNotificationClick = openSession;
    return () => {
      app.onNotificationClick = undefined;
    };
  }, []);
  const cards = screen?.kind === "session" && screen.cards === true;
  const setCards = (on: boolean) => open && nav.set({ screen: { kind: "session", sessionId: open.id, cards: on } });
  const asked = open ? openCount(requests, open.id) : 0;

  const [query, setQuery] = useState("");
  const file = screen?.kind === "file" ? screen : undefined;
  const openFile = (path: string, line?: number) => nav.set({ tab: "files", screen: { kind: "file", path, line } });
  // A file belongs to the project it was opened in.
  const was = useRef(projectId);
  useEffect(() => {
    if (was.current && was.current !== projectId && nav.get().screen?.kind === "file") nav.set({ screen: undefined });
    was.current = projectId;
  }, [projectId]);

  // A retry in flight keeps the offline screen up.
  const lost = useRef(false);
  if (conn.status === "disconnected") lost.current = true;
  else if (conn.status !== "connecting") lost.current = false;

  if (conn.status === "unauthorized" || conn.status === "outdated") {
    return (
      <Frame nav={nav} title={app.machine}>
        <div class="phone-page">
          <h1>{conn.status === "outdated" ? "Update this page" : "This window's key no longer works"}</h1>
          <p>
            {conn.status === "outdated" ? "The machine speaks a newer protocol." : "Open the new address Flockdeck printed on the machine."}
          </p>
          <Button variant="primary" onClick={() => location.reload()}>
            Reload
          </Button>
        </div>
      </Frame>
    );
  }

  let body: ComponentChildren;
  if (lost.current) body = <Unreachable />;
  else if (!everConnected) body = <Connecting />;
  else if (open && cards)
    body = <Cards key={open.id} session={open} onTerminal={() => setCards(false)} onBack={() => nav.set({ screen: undefined })} />;
  // A card that arrives does not take the terminal away while it is typed in.
  else if (open)
    body = (
      <>
        {asked > 0 && (
          <Button variant="primary" onClick={() => setCards(true)}>
            {asked === 1 ? "Claude is asking. Show the card" : `Claude is asking. Show ${asked} cards`}
          </Button>
        )}
        <PhoneTerminal key={open.id} session={open} />
      </>
    );
  // p-files keeps the search field above the file; typing in it searches.
  else if (file)
    body = (
      <>
        <div class="phone-file-search">
          <input
            class="input"
            type="search"
            aria-label="Search files and text"
            placeholder="Search files and text"
            onInput={(e) => (setQuery(e.currentTarget.value), nav.set({ screen: undefined }))}
          />
        </div>
        <File key={file.path} path={file.path} line={file.line} />
      </>
    );
  else if (tab === "sessions") body = <Roster onOpen={openSession} onStart={() => nav.set({ tab: "start" })} />;
  else if (tab === "start") body = <Start onStarted={openSession} />;
  else if (tab === "review") body = <Review onOpen={openFile} />;
  else if (tab === "files") body = <Search query={query} onQuery={setQuery} onOpen={openFile} />;
  else body = <More onFullIde={onFullIde} />;

  // Sessions is headed by the machine, Review by the folder it shows.
  function rootTitle(): string {
    if (tab === "sessions") return app.machine;
    if (tab === "review" && typeof status === "object") return checkoutName({ checkout: status.checkout.path }) || (app.project?.name ?? tabNames[tab]);
    return tabNames[tab];
  }

  return (
    <Frame nav={nav} title={everConnected && !lost.current ? (open?.name ?? file?.path.split("/").pop() ?? rootTitle()) : app.machine} offline={lost.current}>
      <ViewOnly />
      <Cutover />
      {body}
      <Dialogs />
      <SpawnAsk />
      <Toast onOpen={openSession} />
    </Frame>
  );
}

/** The status line, the title, the screen and the tab bar. */
export function Frame(p: { nav: Store<Nav>; title: string; offline?: boolean; children: ComponentChildren }) {
  const remote = useContext(RemoteContext);
  const { tab, screen } = useStore(p.nav);
  return (
    <div class="phone">
      <div class={"phone-status" + (p.offline ? " is-offline" : "")} role="status">
        <span>{p.offline ? "offline" : remote ? "sealed" : "this network"}</span>
      </div>
      <header class="phone-head">
        {!screen && <Logo />}
        {screen && (
          <button type="button" class="phone-back" onClick={() => p.nav.set({ screen: undefined })}>
            ‹ Back
          </button>
        )}
        <h1>{p.title}</h1>
      </header>
      <main class="phone-body">{p.children}</main>
      <nav class="phone-tabs" aria-label="Sections">
        {tabs.map((t) => (
          <button key={t} type="button" aria-current={t === tab ? "page" : undefined} onClick={() => p.nav.set({ tab: t, screen: undefined })}>
            {tabNames[t]}
          </button>
        ))}
      </nav>
    </div>
  );
}

/** The desktop window, or the companion on a narrow screen. */
export function Adaptive(p: { desk: () => ComponentChildren }) {
  const { width } = useAppState();
  const [full, setFull] = useState(false);
  // Chosen once on a narrow screen, the desktop client stays.
  return width === "phone" && !full ? <PhoneShell onFullIde={() => setFull(true)} /> : <>{p.desk()}</>;
}
