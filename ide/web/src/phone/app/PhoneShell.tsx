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
import { useApp, useAppState, useWindow } from "../../app/ctx.ts";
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
import { baseOf } from "../../files/ops.ts";
import { answerAsks, onPushTap, takePushTap, tapTarget } from "./pushTap.ts";

interface PhoneProps {
  /** Leaves the companion for the desktop client. */
  onFullIde: () => void;
  /** The page was opened by a tap on a push notification. */
  fromPush?: boolean;
}

export function PhoneShell({ onFullIde, fromPush }: PhoneProps) {
  const app = useApp();
  const { conn, everConnected, sessions, toast, projectId, requests, status } = useAppState();
  const nav = useMemo(createNav, []);
  const { tab, screen } = useStore(nav);

  useWindow(app);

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

  // What is on screen here, not the desk's tabs, decides what is notified.
  const shownId = useRef<string | undefined>(undefined);
  shownId.current = open?.id;
  useEffect(() => {
    app.onNotificationClick = openSession;
    app.showing = () => (shownId.current ? [shownId.current] : []);
    return () => {
      app.onNotificationClick = undefined;
      app.showing = undefined;
    };
  }, []);
  // A push notification tapped: acted on once the sessions are known.
  const [tapped, setTapped] = useState(!!fromPush);
  useEffect(() => onPushTap(() => setTapped(true)), []);
  useEffect(() => {
    if (!tapped || !sessions) return;
    setTapped(false);
    const id = tapTarget(sessions);
    if (id) openSession(id);
    else nav.set({ tab: "sessions", screen: undefined });
  }, [tapped, sessions]);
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
            {conn.status === "outdated" ? "The machine runs a newer version." : "Open the new address Flockdeck printed on the machine."}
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
  // Files keeps the search field above the file, and typing in it searches. It
  // is the same Search either way, so the field keeps the focus.
  else if (file || tab === "files")
    body = (
      <Search
        query={query}
        onQuery={(q) => (setQuery(q), file && nav.set({ screen: undefined }))}
        onOpen={openFile}
        file={file && <File key={file.path} path={file.path} line={file.line} />}
      />
    );
  else if (tab === "sessions") body = <Roster onOpen={openSession} onStart={() => nav.set({ tab: "start" })} />;
  else if (tab === "start") body = <Start onStarted={openSession} />;
  else if (tab === "review") body = <Review onOpen={openFile} />;
  else body = <More onFullIde={onFullIde} />;

  // Sessions is headed by the machine, Review by the folder it shows.
  function rootTitle(): string {
    if (tab === "sessions") return app.machine;
    if (tab === "review" && typeof status === "object") return checkoutName({ checkout: status.checkout.path }) || (app.project?.name ?? tabNames[tab]);
    return tabNames[tab];
  }

  return (
    <Frame nav={nav} title={everConnected && !lost.current ? (open?.name ?? (file && baseOf(file.path)) ?? rootTitle()) : app.machine} offline={lost.current}>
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
        <span>{p.offline ? "offline" : remote ? "encrypted" : "local network"}</span>
      </div>
      <header class="phone-head">
        {!screen && <Logo />}
        {screen && (
          <button type="button" class="phone-back" onClick={() => p.nav.set({ screen: undefined })}>
            <span aria-hidden="true">‹</span> Back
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
  // The mark of a page opened by a tap leaves the address whichever client
  // is shown; only the phone acts on it.
  const [fromPush] = useState(() => !!globalThis.location && takePushTap(location, (url) => history.replaceState(null, "", url)));
  // Chosen once on a narrow screen, the desktop client stays.
  const phone = width === "phone" && !full;
  const isPhone = useRef(phone);
  isPhone.current = phone;
  useEffect(() => answerAsks(() => isPhone.current), []);
  return phone ? <PhoneShell onFullIde={() => setFull(true)} fromPush={fromPush} /> : <>{p.desk()}</>;
}
