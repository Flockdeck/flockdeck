// The phone companion (under 700 px): a header, one screen and five tabs. It
// runs on the same controller as the desktop window.
import type { ComponentChildren } from "preact";
import { useContext, useEffect, useMemo, useRef, useState } from "preact/hooks";
import "./phone.css";
import "../sessions/sessions.css";
import "../term/term.css";
import "../start/start.css";
import "../files/files.css";
import "../review/review.css";
import { useApp, useAppPick, useWindow } from "../../app/ctx.ts";
import { Announcer } from "../../app/announce.tsx";
import { ToastWords } from "../../app/toastWords.tsx";
import { Opener } from "../../app/open.ts";
import type { Tab } from "../../app/layout.ts";
import type { HistoryView } from "../files/Histories.tsx";
import { SpawnAsk } from "../../team/SpawnQuestion.tsx";
import { useSelect, useStore, type Store } from "../../app/store.ts";
import { Button } from "../../controls/Button.tsx";
import { Announce } from "../../controls/Announce.tsx";
import { refocus } from "../../controls/opener.ts";
import { Logo } from "../../controls/Icon.tsx";
import { checkoutName, waitingCount } from "../../sessions/order.ts";
import { branchTitle, editedPath, stateLine } from "../../sessions/row.ts";
import { versionText } from "../../devices/trouble.ts";
import { ProviderBadge } from "../../providers/ProviderBadge.tsx";
import { RemoteContext, ViewOnly } from "../../devices/Remote.tsx";
import { Roster } from "../sessions/Roster.tsx";
import { lazy } from "../../app/lazy.tsx";
import { useNewAddress } from "../../app/newAddress.tsx";
import { openCount } from "../cards/count.ts";
import { createNav, tabs, tabNames, type Nav } from "./nav.ts";
import { PhoneNav } from "./navContext.ts";
import { useKeyboard } from "./keyboard.ts";
import { Connecting, Unreachable } from "./Offline.tsx";
import type { Session } from "../../../../proto/ts/proto.ts";
import { baseOf } from "../../files/paths.ts";
import { onPushTap, tapIsFor } from "./pushTap.ts";
import { tapTarget, type TapTarget } from "./tapTarget.ts";
import { roster } from "../sessions/groups.ts";
import { followBack } from "./back.ts";
import { visible } from "../../app/text.ts";
import { WhatsNewNotice } from "../../whatsnew/Notice.tsx";
import { StateNotices } from "../../app/StateNotices.tsx";
import { DiskFull } from "../../app/DiskFull.tsx";

interface PhoneProps {
  /** The page was opened by a tap on a push notification. */
  fromPush?: boolean;
  /** How long a drop lasts before the band says so, in milliseconds; bandAfterMs unless given. */
  bandAfter?: number;
}

/**
 * A phone that wakes, comes back to the page or changes network has often
 * connected again within this many milliseconds. Until then the status line
 * says offline and the band, with its buttons, stays away.
 */
export const bandAfterMs = 4000;

// A session's terminal loads its code, with xterm.js, the first time one opens.
// The sessions tab is where the phone starts; the others load their code
// the first time they are shown.
const Start = lazy(() => import("../start/Start.tsx").then((m) => m.Start));
const Search = lazy(() => import("../files/Search.tsx").then((m) => m.Search));
const File = lazy(() => import("../files/File.tsx").then((m) => m.File), "Opening...");
const Review = lazy(() => import("../review/Review.tsx").then((m) => m.Review));
const More = lazy(() => import("../more/More.tsx").then((m) => m.More));
// A session's cards load the first time they show, as the roster comes first.
const Cards = lazy(() => import("../cards/Cards.tsx").then((m) => m.Cards));
const Team = lazy(() => import("../team/Team.tsx").then((m) => m.Team));
const Reader = lazy(() => import("../start/Reader.tsx").then((m) => m.Reader));
// Dialogs and notices load after the first screen, which shows neither.
const overlays = () => import("../../app/Overlays.tsx");
const Dialogs = lazy(() => overlays().then((m) => m.Dialogs), "");
const Toast = lazy<Parameters<typeof import("../../app/Overlays.tsx").Toast>[0] & object>(() => overlays().then((m) => m.Toast), "");

const Branch = lazy(() => import("../review/Branch.tsx").then((m) => m.Branch));
const WhatsNewView = lazy(() => import("../../whatsnew/WhatsNew.tsx").then((m) => m.WhatsNewView));
const Histories = lazy(() => import("../files/Histories.tsx").then((m) => m.Histories));
// Shown over an open session only, which waits for its terminal's code anyway.
const LimitNotice = lazy(() => import("../../limits/LimitNotice.tsx").then((m) => m.LimitNotice), "");
const StuckNotice = lazy(() => import("../../sessions/StuckNotice.tsx").then((m) => m.StuckNotice), "");
const HelpersLine = lazy(() => import("../../sessions/Helpers.tsx").then((m) => m.HelpersLine), "");
const PhoneTerminal = lazy(() => import("../term/PhoneTerminal.tsx").then((m) => m.PhoneTerminal), "Loading terminal...");

export function PhoneShell({ fromPush, bandAfter = bandAfterMs }: PhoneProps) {
  const app = useApp();
  const { conn, everConnected, toast, projectId, requests, status } = useAppPick("conn", "everConnected", "toast", "projectId", "requests", "status", "projects");
  const nav = useMemo(createNav, []);
  const { tab, screen, reviewFile } = useStore(nav);
  // Of the sessions, only what the shell draws: it is drawn again when one of
  // these changes, not for every session's event.
  const { known, open, branchOf, nextAsking, waiting } = useSelect(app.store, (st) => {
    const all = st.sessions;
    const find = (id: string) => all?.find((s) => s.id === id);
    const open = screen?.kind === "session" ? find(screen.sessionId) : undefined;
    // The session that has waited longest for an answer, after the one open.
    const nextAsking =
      open && screen?.kind === "session" && screen.cards === true
        ? roster(all ?? []).find((g) => g.title === "Needs you")?.sessions.find((s) => s.id !== open.id && openCount(st.requests, s.id) > 0)
        : undefined;
    return { known: !!all, open, branchOf: screen?.kind === "branch" ? find(screen.sessionId) : undefined, nextAsking, waiting: waitingCount(all) };
  });

  useWindow(app);
  // The system's back gesture closes the screen that is open.
  useEffect(() => followBack(nav, history, window), [nav]);
  useEffect(() => app.statusOnDemand(), [app]);

  // A session's project is the one Review and Files then show.
  const openSession = (sessionId: string) => {
    const s = app.state.sessions?.find((x) => x.id === sessionId);
    if (!s) return;
    // A session that is asking opens on its cards.
    const show = () => nav.set({ tab: "sessions", screen: { kind: "session", sessionId, cards: openCount(app.state.requests, sessionId) > 0 } });
    if (app.state.projects?.some((x) => x.id === s.projectId)) app.switchProject(s.projectId, show);
    else show();
  };
  // In the session's project, whose branch its merge card merges into.
  const showBranch = (sessionId: string, worktrees: string[] = [], worktree = worktrees[0]) => {
    const s = app.state.sessions?.find((x) => x.id === sessionId);
    const show = () => nav.set({ tab: "sessions", screen: { kind: "branch", sessionId, ...(worktree && { worktree, worktrees }) } });
    if (s && app.state.projects?.some((x) => x.id === s.projectId)) app.switchProject(s.projectId, show);
    else show();
  };
  const showTeam = () => nav.set({ tab: "sessions", screen: { kind: "team" } });
  const showWhatsNew = () => nav.set({ tab: "more", screen: { kind: "whatsNew" } });
  // Its Review is of the session's project and folder.
  // With file, Review opens on that file's diff, as the folder it shows names it.
  const review = (s: Pick<Session, "projectId" | "checkout">, file?: string) =>
    app.toSessionFolder(s, () => nav.set({ tab: "review", screen: undefined, reviewFile: file && editedPath(app.state.checkout || app.project?.root || "", s.checkout, file) }));
  // One that ended leaves the list, and its screen goes with it.
  useEffect(() => {
    if (screen?.kind === "session" && known && !open) nav.set({ screen: undefined });
    if (screen?.kind === "branch" && known && !branchOf) nav.set({ screen: undefined });
  }, [screen, known, open, branchOf]);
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
    // A file a terminal's link names opens on the Files tab, in its checkout.
    app.onOpenFile = (f) => nav.set({ tab: "files", screen: { kind: "file", path: f.path, line: f.line, checkout: f.checkout } });
    return () => {
      app.onNotificationClick = undefined;
      app.showing = undefined;
      app.onOpenFile = undefined;
    };
  }, []);
  // A push notification tapped: acted on once the sessions are known.
  const [tapped, setTapped] = useState(!!fromPush);
  const [compared, setCompared] = useState<HistoryView>();
  // A tap for another machine is the remote window's to open.
  const machineId = useContext(RemoteContext)?.machineId;
  useEffect(() => onPushTap((tap) => tapIsFor(tap, machineId) && setTapped(true)), []);
  // With the requests read too, so that a session waiting on one opens on its cards.
  const { requestsRead } = useAppPick("requestsRead");
  useEffect(() => {
    const sessions = app.state.sessions;
    if (!tapped || !sessions || !requestsRead) return;
    setTapped(false);
    // A Watch device, or a host without remote, has no devices to show.
    void app.transport.call("devices.list", {}).then(
      (l) => go(tapTarget(sessions, Date.now(), l.devices ?? [])),
      () => go(tapTarget(sessions)),
    );
  }, [tapped, known, requestsRead]);
  const go = (target: TapTarget | undefined) => {
    if (target?.kind === "devices") nav.set({ tab: "more", screen: undefined });
    else if (target?.kind === "session") openSession(target.sessionId);
    else if (target?.kind === "branch") showBranch(target.sessionId);
    else if (target?.kind === "team") showTeam();
    else nav.set({ tab: "sessions", screen: undefined });
  };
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
  // Said when the connection is back, since the band only goes away.
  const [back, setBack] = useState("");
  const wasLost = useRef(false);
  useEffect(() => {
    if (wasLost.current && !lost.current && conn.status === "connected") setBack(`Connected to ${app.machine} again.`);
    else if (lost.current) setBack("");
    wasLost.current = lost.current;
  }, [lost.current, conn.status]);
  // Once connected, a drop that lasts shows the band.
  const [lasted, setLasted] = useState(false);
  useEffect(() => {
    setLasted(false);
    if (!lost.current || !everConnected) return;
    const t = setTimeout(() => setLasted(true), bandAfter);
    return () => clearTimeout(t);
  }, [lost.current, everConnected]);

  if (conn.status === "outdated") {
    return (
      <Frame nav={nav} title={app.machine}>
        <div class="phone-page">
          <h2>Update this page</h2>
          <p>{versionText(app.machine)}</p>
          <Button variant="primary" onClick={() => location.reload()}>
            Reload
          </Button>
        </div>
      </Frame>
    );
  }
  if (conn.status === "unauthorized") {
    return (
      <Frame nav={nav} title={app.machine}>
        <NewToken />
      </Frame>
    );
  }

  let body: ComponentChildren;
  // Once connected, a drop keeps the screen it was on, under a band that says so.
  const over = lost.current && everConnected && lasted;
  if (lost.current && !everConnected) body = <Unreachable />;
  else if (!everConnected) body = <Connecting />;
  // A comparison opened from the Branches popup, over the screen it came from.
  else if (compared) body = <Histories first={compared} back="Back" onClose={() => setCompared(undefined)} onOpenFile={openFile} />;
  else if (open && cards)
    body = (
      <Cards
        key={open.id}
        session={open}
        onTerminal={() => setCards(false)}
        onBack={() => nav.set({ screen: undefined })}
        next={nextAsking && { name: nextAsking.name, open: () => openSession(nextAsking.id) }}
      />
    );
  // A card that arrives does not take the terminal away while it is typed in.
  else if (open)
    body = (
      <PhoneTerminal
        key={open.id}
        session={open}
        notice={
          // On the page before a card arrives, so a screen reader reads it,
          // and above the keys, where the thumb is.
          <>
          <div class="phone-asking" role="status">
            {open.state === "limited" && <p class="muted">{stateLine(open)}</p>}
            {/* Asked with no card, Claude's choices come up above the keys with nothing read out. */}
            {asked === 0 && open.state === "waiting" && open.waitingFor === "permission" && <p class="muted">{open.tool ? `Claude is asking to use ${open.tool}. Answer below.` : "Claude is asking. Answer below."}</p>}
            {asked > 0 && (
              <Button variant="primary" onClick={() => setCards(true)}>
                {asked === 1 ? "Claude is asking. Show the card" : `Claude is asking. Show ${asked} cards`}
              </Button>
            )}
          </div>
          {/* Apart from the status, whose text is read out as it changes, not its buttons. */}
          <LimitNotice session={open} add={{ where: "More", open: () => nav.set({ tab: "more", screen: undefined, moreSeek: "addProvider" }) }} />
          <StuckNotice session={open} />
          <HelpersLine session={open} onOpen={openSession} onTeam={showTeam} />
          </>
        }
      />
    );
  // Files keeps the search field above the file, and typing in it searches. It
  // is the same Search either way, so the field keeps the focus.
  else if (file || tab === "files")
    body = (
      <Search
        query={query}
        onQuery={(q) => (setQuery(q), file && nav.set({ screen: undefined }))}
        onOpen={openFile}
        file={file && <File key={`${file.checkout ?? ""}\n${file.path}`} path={file.path} checkout={file.checkout} line={file.line} onOpenFile={openFile} />}
      />
    );
  else if (branchOf) {
    const set = screen?.kind === "branch" ? (screen.worktrees ?? []) : [];
    body = (
      <Branch
        session={branchOf}
        at={(screen?.kind === "branch" && screen.worktree) || branchOf.checkout}
        set={set}
        onBranch={(w) => showBranch(branchOf.id, set, w)}
        review={(checkout, f) => review({ ...branchOf, checkout }, f)}
        reviewDiff={(checkout, file) =>
          app.toSessionFolder(branchOf, () => {
            app.store.set({ focusReview: checkout, focusReviewFile: file });
            nav.set({ tab: "review", screen: undefined, reviewFile: undefined });
          })
        }
        onBack={() => nav.set({ screen: undefined })}
      />
    );
  } else if (screen?.kind === "team")
    body = <Team onOpen={openSession} onBranch={showBranch} onBack={() => nav.set({ screen: undefined })} onStartTeam={(startRole) => nav.set({ tab: "start", screen: undefined, startMode: "new", startRole })} />;
  else if (tab === "sessions") body = <Roster onOpen={openSession} onBranch={showBranch} onStart={() => nav.set({ tab: "start" })} onTeam={showTeam} onReview={() => nav.set({ tab: "review", screen: undefined, reviewFile: undefined })} />;
  else if (screen?.kind === "conversation" && !app.watchOnly)
    body = <Reader key={screen.conversationId} projectId={screen.projectId} conversationId={screen.conversationId} onStarted={openSession} onBack={() => nav.set({ screen: undefined })} />;
  else if (tab === "start") body = <Start onStarted={openSession} />;
  else if (tab === "review") body = <Review onOpen={openFile} show={reviewFile} />;
  else if (screen?.kind === "whatsNew")
    body = (
      <>
        <WhatsNewView />
        {/* At the bottom, where the thumb is; the header's Back is at the top. */}
        <div class="phone-page">
          <Button onClick={() => nav.set({ screen: undefined })}>Back to More</Button>
        </div>
      </>
    );
  else body = <More onWhatsNew={showWhatsNew} />;

  // Sessions is headed by the machine, Review by the folder it shows.
  function rootTitle(): string {
    if (tab === "sessions") return app.machine;
    if (tab === "review" && typeof status === "object") return checkoutName({ checkout: status.checkout.path }) || (app.project?.name ?? tabNames[tab]);
    return tabNames[tab];
  }

  return (
    <Frame nav={nav} badge={everConnected && open ? <ProviderBadge id={open.provider} /> : undefined} title={everConnected ? (open?.name ?? (branchOf && branchTitle(branchOf)) ?? (file && visible(baseOf(file.path))) ?? (screen?.kind === "conversation" ? visible(screen.title) : undefined) ?? rootTitle()) : app.machine} offline={lost.current} waiting={waiting}>
      <ViewOnly />
      {over && <Unreachable over />}
      <DiskFull />
      <StateNotices />
      <Announce text={back} />
      <PhoneNav.Provider value={nav}>{body}</PhoneNav.Provider>
      <Opener.Provider value={(t: Tab) => (t.kind === "compareBranches" ? setCompared(t) : app.open(t))}>
        <Overlay kind="dialog">
          <Dialogs />
        </Overlay>
      </Opener.Provider>
      <SpawnAsk />
      <Announcer />
      <WhatsNewNotice onRead={showWhatsNew} />
      {/* On the page before a notice, which is drawn only once there is one. */}
      <ToastWords />
      <Overlay kind="toast">
        <Toast
          words={false}
          onOpen={openSession}
          onReview={(id) => {
            const s = app.state.sessions?.find((x) => x.id === id);
            if (s) review(s);
          }}
        />
      </Overlay>
    </Frame>
  );
}

/**
 * children, drawn only while there is a dialog or a notice to show, so their
 * code is not loaded before then. It is fetched once the phone is up, so the
 * first one shows at once.
 */
function Overlay(p: { kind: "dialog" | "toast"; children: ComponentChildren }) {
  const shown = !!useAppPick(p.kind)[p.kind];
  useEffect(() => {
    const idle = setTimeout(() => void overlays().catch(() => {}), 2000);
    return () => clearTimeout(idle);
  }, []);
  return shown ? <>{p.children}</> : null;
}

/** A token the host no longer takes: paste the address it printed since, as on the desk. */
function NewToken() {
  const app = useApp();
  const { connect, field } = useNewAddress(app);
  return (
    <form class="phone-page" onSubmit={(e) => (e.preventDefault(), connect())}>
      <h2>This page's access token no longer works</h2>
      <p>Paste the new address Flockdeck printed on the machine, or run flockdeck there with no command.</p>
      {field}
      <Button variant="primary" submit>
        Connect
      </Button>
    </form>
  );
}

/** The status line, the title, the screen and the tab bar. */
export function Frame(p: { nav: Store<Nav>; title: string; badge?: ComponentChildren; offline?: boolean; waiting?: number; children: ComponentChildren }) {
  const remote = useContext(RemoteContext);
  const { tab, screen } = useStore(p.nav);
  // From any tab, the sessions that need an answer are counted on Sessions.
  const asking = p.waiting ?? 0;
  const root = useRef<HTMLDivElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const typing = useKeyboard(root);
  const pressedKey = useScreenFocus(root, heading, tab, screen);
  return (
    <div ref={root} class={"phone" + (typing ? " is-typing" : "")} onClickCapture={(e) => (pressedKey.current = keyOf(e.target))}>
      <div class={"phone-status" + (p.offline ? " is-offline" : "")} role="status">
        <span>{linkWord(!!p.offline, !!remote, globalThis.location?.hostname ?? "localhost")}</span>
      </div>
      <header class="phone-head">
        {!screen && <Logo />}
        {screen && (
          <button type="button" class="phone-back" onClick={() => p.nav.set({ screen: undefined })}>
            <span aria-hidden="true">‹</span> Back
          </button>
        )}
        <h1 ref={heading} tabIndex={-1}>
          {p.title}
        </h1>
        {/* Beside the title, not in it: the heading is what a screen reader announces. */}
        {p.badge}
      </header>
      <main class="phone-body">{p.children}</main>
      <nav class="phone-tabs" aria-label="Sections">
        {tabs.map((t) => (
          <button key={t} type="button" aria-current={t === tab ? "page" : undefined} onClick={() => p.nav.set({ tab: t, screen: undefined, reviewFile: undefined })}>
            {tabNames[t]}
            {t === "sessions" && asking > 0 && <span class="phone-tab-count"> {asking === 1 ? "1 waiting" : `${asking} waiting`}</span>}
          </button>
        ))}
      </nav>
    </div>
  );
}

/**
 * How the page reaches its machine, for the status line: through the relay,
 * encrypted; from the machine itself; or over the network the two share.
 */
export function linkWord(offline: boolean, remote: boolean, host: string): string {
  if (offline) return "offline";
  if (remote) return "encrypted";
  return host === "localhost" || host === "[::1]" || host.startsWith("127.") ? "this machine" : "this network";
}

/** The data-focus-key of the control target is in, if any. */
const keyOf = (target: EventTarget | null) => (target as Element | null)?.closest?.("[data-focus-key]")?.getAttribute("data-focus-key") ?? undefined;

/**
 * A screen that opens or a tab that changes takes the focus to its heading,
 * when the control that had it went with the old screen, so a screen reader
 * starts at the top. Back gives it to the row the screen was opened from.
 * Returns the ref the frame records the last pressed row's key in.
 */
function useScreenFocus(root: { current: HTMLElement | null }, heading: { current: HTMLElement | null }, tab: string, screen: object | undefined) {
  const pressed = useRef<string | undefined>(undefined);
  const openedFrom = useRef<string | undefined>(undefined);
  const was = useRef<{ tab: string; screen: object | undefined } | undefined>(undefined);
  useEffect(() => {
    const before = was.current;
    was.current = { tab, screen };
    if (!before) return;
    if (screen && !before.screen) openedFrom.current = pressed.current;
    const back = !screen && before.screen && before.tab === tab ? openedFrom.current : undefined;
    const row = () => (back ? [...(root.current?.querySelectorAll<HTMLElement>("[data-focus-key]") ?? [])].find((e) => e.getAttribute("data-focus-key") === back) : undefined);
    refocus(row, heading.current);
  }, [tab, screen]);
  return pressed;
}
