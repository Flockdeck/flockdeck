// Window state and the actions that change it.
import { ownerOnly } from "../devices/owneronly.ts";
import type { EditsDialog } from "../editor/lsp/Preview.tsx";
import type { Change, ClaudeStatus, LastCommit, PendingRequest, Project, Repo, RunConfig, Session, Settings, SettingsPatch, StatusResult, Terminal, Usage, WhatsNew, ProviderList, StateNotice } from "../../../proto/ts/proto.ts";
import { pageNotifier, readSettings, writeSettings, type Notifier, type NotifySettings } from "../notify/notify.ts";
import { addNotice, type Notice } from "../notify/recent.ts";
import { hostHas } from "./hostcaps.ts";
import { shared } from "./reads.ts";
import { ordered } from "./latest.ts";
import { burstText, joinBurst, mayAlert, type Burst } from "../notify/burst.ts";
import { announce } from "./spoken.ts";
import { limitedText } from "../limits/text.ts";
import type { TodoScope } from "../todo/model.ts";
import { offer, storedSeen } from "../whatsnew/model.ts";
import type { Answered } from "../phone/cards/model.ts";
import type { RebaseSpec } from "../gitlog/Rebase.tsx";
import type { ResetSpec } from "../gitlog/Reset.tsx";
import type { NewTagSpec } from "../gitlog/NewTag.tsx";
import type { NewFromTemplateSpec } from "../files/NewFromTemplate.tsx";
import type { ConnectionState, HostError, PipelinedRead, Transport } from "../net/transport.ts";
import { whileHidden } from "./hidden.ts";
import { offerReload } from "./updated.ts";
import type { ShownPage } from "./reads.ts";
import { defaults } from "../settings/defaults.ts";
import { HostSettings } from "../settings/host.ts";
import { Buffers, fileKey, isDirty, type FileRef } from "../files/buffers.ts";
import { mayMoveGit, nextSession, nextWaiting, termSize, waiting, waitingText } from "../sessions/order.ts";
import { Requests, type AnswerExtra } from "../sessions/requests.ts";
import type { Git, GitAction, GitOptions } from "../changes/git.ts";
import { noCommit } from "../changes/commit.ts";
import { commitDraft, keepCommitDraft, type DraftPlace } from "../changes/draft.ts";
import type { LastRun } from "../runs/runs.ts";
import { Forecast, newClashes, newClashText, type ForecastState } from "../trees/forecast.ts";
import type { Desk, DeskHost } from "../desk/desk.ts";
import type { Place } from "../nav/places.ts";
import { createStore, holdViews, releaseViews, type Store } from "./store.ts";
import type { Area, PaneId, Panes, Place as PanePlace, Rect } from "../dock/state.ts";
import { followBadge, followFavicon, followTitle } from "./favicon.ts";
import { readGrouping } from "../sessions/grouping.ts";
import { activeTab, emptyLayout, tabId, widthClass, type Viewport, type Layout, type Tab, type Width, isSmall } from "./layout.ts";
import { plural, versionName, visible } from "./text.ts";
import { errorText, withDetail, saidByDialog } from "./errors.ts";
import { within } from "../files/ops.ts";
import { memoryStorage, type Storage } from "./storage.ts";
import { RepoReads, wantsRead, type RepoChange, type RepoRead } from "../repos/reads.ts";
import { rememberMessage } from "../changes/messages.ts";
import { isScratch, ScratchCheckout } from "../scratch/model.ts";
import { chosenRepo, gitFile, projectFile, repoAtFolder, repoFolder, repoOfPath, sameCheckout, severalRepos, type GitFile } from "../repos/repos.ts";

/** The panes that were tool windows, which the stripe shows and hides. */

/** Where this device keeps its screen reader mode for terminals. */
const screenReaderKey = "flockdeck.screenReader";
/** How long apart, in ms, a file's delete and its text's appearing elsewhere are taken as one rename. */
const renameWindow = 3000;
export type Tool = Extract<PaneId, "files" | "sessions" | "needs" | "changes" | "team" | "review" | "structure">;
/** What the Problems pane shows. */
export type ResultsView = "usages" | "hierarchy" | "problems" | "todo" | "bookmarks";
/** A view of the panes that were at the bottom: the Problems pane's views, and the panes of their own. */
export type DockView = ResultsView | Extract<PaneId, "terminal" | "debug" | "tests">;

export interface Toast {
  title: string;
  text: string;
  sessionId?: string;
  /** A notice about a session's state, which goes once the state does. */
  waiting?: boolean;
  /** A button on the notice, such as Undo. Pressing it closes the notice. */
  action?: { label: string; run: () => void };
  /** The session is a helper whose branch is there to review. */
  review?: boolean;
  /** The sessions a notice of several names, which later ones of the same kind join. */
  burst?: string[];
}

export type DialogSpec =
  // Under the text: a block of code, then a line, or a table of facts.
  /** check is a box under the text; each action is told whether it is ticked. */
  | { kind: "confirm"; title: string; text: string; code?: string; note?: string; facts?: [string, string][]; check?: { label: string; on: boolean }; action: string; busy: string; danger?: boolean; run: (checked?: boolean) => Promise<void>; other?: { action: string; run: (checked?: boolean) => Promise<void> } }
  // A name to give: what the field is called and the button default to a rename's.
  | { kind: "rename"; title: string; value: string; label?: string; action?: string; run: (name: string) => Promise<void> }
  | { kind: "branches" }
  | { kind: "push" }
  | { kind: "pullChoice"; text: string }
  | ({ kind: "newTag" } & NewTagSpec)
  | ({ kind: "newFromTemplate" } & NewFromTemplateSpec)
  | ({ kind: "rebase" } & RebaseSpec)
  | ({ kind: "reset" } & ResetSpec)
  | { kind: "unsaved"; keys: string[]; then: () => void }
  | EditsDialog
  // A breakpoint's condition, hit count and log message, set from its dot.
  | { kind: "breakpoint"; path: string; line: number }
  | { kind: "newScratch" }
  | { kind: "help" };

export interface Cursor {
  line: number;
  col: number;
  /** What is selected, when more than a caret is. */
  selected?: Selected;
}

/** The size of a selection: its characters, the lines it touches, and its carets. */
export interface Selected {
  chars: number;
  lines: number;
  carets: number;
}

export interface State {
  conn: ConnectionState;
  /** Whether a connection was ever made, so a drop is told from a start. */
  everConnected: boolean;
  projects: Project[] | undefined;
  projectId: string | undefined;
  /** The working tree Files and Changes show. Empty means the project root. */
  checkout: string;
  /** The project's repositories, once read: one with path "" when the project folder is a repository. */
  repos: Repo[] | undefined;
  /** In a project folder that holds repositories, the one git works on: its path in the folder. */
  repo: string;
  /** The one repository Changes shows of a folder of several; undefined shows them all, grouped. */
  changesRepo: string | undefined;
  /** Each repository's status, for Changes showing them all. */
  repoStatus: Readonly<Record<string, RepoRead>>;
  /** The repositories closed in Changes, which are not read until opened. */
  collapsedRepos: ReadonlySet<string>;
  sessions: Session[] | undefined;
  status: StatusResult | "nogit" | undefined;
  /** Why the last read of the status failed. */
  statusError: string | undefined;
  layout: Layout;
  width: Width;
  /** Where each pane lives and which show, saved on this device: read by the desk as it is attached. */
  panes: Panes | undefined;
  /** The checkout the Review tool window is about. */
  reviewCheckout: string;
  /** What the Problems pane shows. */
  dockView: ResultsView;
  /** The search Replace in files was last opened with. */
  replaceSearch: Extract<Tab, { kind: "replace" }>;
  dockTerms: Terminal[];
  /** The terminal of the Sign in to Claude tab. */
  signinTerm: string | undefined;
  /** Whether Claude Code is installed on the host and signed in, once asked; undefined while unknown. */
  claude: ClaudeStatus | undefined;
  dockActive: string | undefined;
  /** The project's run configurations. */
  runs: RunConfig[];
  /** Where the host moved run configurations it could not read, until the person has seen it. */
  runsUnreadable: string | undefined;
  lastRun: LastRun | undefined;
  /** query: what the search starts with, such as the selected text; mask: the files it reads, if not the kept mask. */
  /** Search, open. find opens Find in terminal, on the terminal term when given. */
  command: { chip: string; find?: boolean; term?: string; query?: string; mask?: string } | undefined;
  dialog: DialogSpec | undefined;
  toast: Toast | undefined;
  /** The notes of the release the host runs, once read; offered says the notice after an update is showing. */
  whatsNew: (WhatsNew & { offered: boolean }) | undefined;
  /** The state files the host could not read and moved aside, until dismissed; read by an Owner window only. */
  stateNotices: StateNotice[];
  /** The notices this window has shown, newest first. */
  notices: Notice[];
  /** Which files the TODO view lists. */
  todoScope: TodoScope;
  /** The file Files is asked to show and select, of Scratches with scratch; n tells one ask from the next. */
  selectInFiles: { path: string; n: number; scratch?: boolean } | undefined;
  /** What Claude is waiting on, and what was recently. */
  requests: PendingRequest[];
  /** Whether requests has been read since connecting, so that an empty list means none. */
  requestsRead: boolean;
  /** What this window answered, by request id. */
  answers: Record<string, Answered>;
  notify: NotifySettings;
  /** Terminals read as lines by a screen reader: this device's choice, as a screen reader is. */
  screenReader: boolean;
  cursor: Cursor | undefined;
  /** Undefined from a host without usage. */
  usage: Usage | undefined;
  /**
   * The providers and presets, one list for every view, kept by the host's
   * providers.changed events. Undefined until read, on a watch-only device
   * and from a host without providers.
   */
  providers: ProviderList | undefined;
  /** The host's settings; the defaults until it has said. */
  settings: Settings;
  /** The section the settings tab shows. */
  settingsPage: string;
  /** A shortcut is being recorded, so keys are not actions. */
  recording: boolean;
  /** The session whose Queue prompt form is open, from its header, menu or Search. */
  queueing?: string | undefined;
  /** The checkout whose review diff takes the focus once it is drawn, once. */
  focusReview?: string | undefined;
  /** The file of that diff that takes the focus in place of its first change, by its path from the top of the repository. */
  focusReviewFile?: string | undefined;
  /** Work typed for a new session, carried to the team tab's task by Start a team instead, once. */
  teamTask?: string | undefined;
  /** The helper the team tab picks when it opens, from the Team tool window, once. */
  teamPick?: string | undefined;
  /** Rises when folders may have changed on disk. */
  treeTick: number;
  pushRejected: string | undefined;
  /** The commit being written. It belongs to one checkout of one project. */
  commitMessage: string;
  unchecked: ReadonlySet<string>;
  /** The commit that the next commit replaces, while Amend is on. */
  amending: LastCommit | undefined;
  gitBusy: GitAction | "commit" | undefined;
  gitError: string | undefined;
  /** Why the host is not on the relay; undefined while it is. */
  relayDown: "unreachable" | "refused" | undefined;
  /** This window quit the host. Cleared when a host answers again. */
  quit: boolean;
  /** On a phone, the desktop window was chosen over the phone layout. */
  fullIde: boolean;
}

/** The CLI does the signing in; Flockdeck never sees the password. */
export const signInCommand = "claude auth login";

export class Controller {
  readonly store: Store<State>;
  readonly buffers: Buffers;
  readonly transport: Transport;
  /** The browser's notifications. Tests put their own here. */
  notifier: Notifier = pageNotifier();
  /** Set by the phone companion, which shows a session its own way. */
  onNotificationClick: ((sessionId: string) => void) | undefined;
  /**
   * Where a file opened from outside the editor, such as a terminal's link,
   * shows when the desk's editor is not on screen: the phone's file screen.
   */
  onOpenFile: ((file: { checkout: string; path: string; line?: number; col?: number }) => void) | undefined;
  /** Set by the phone companion: the sessions its screen shows, in place of
   * the desk's tabs, which it does not draw. */
  showing: (() => string[]) | undefined;
  /** Where this window keeps what it remembers between visits. */
  readonly storage: Storage;
  #offs: (() => void)[] = [];
  /** The sessions the session notice on screen names, and when a system notification last showed. */
  #burst: Burst | undefined;
  /** What was last told a screen reader of sessions on screen. */
  #spoken: Burst | undefined;
  #lastAlert: number | undefined;
  /** The sessions the notification out now stands for, by the state it told of. */
  #alerted = new Map<string, string>();
  #termGone = new Set<(id?: string) => void>();
  // The git actions, loaded the first time one is wanted: the list of sessions
  // and their questions, which a phone opens on, need none.
  #gitLoaded?: Promise<Git>;
  readonly #gitOf: () => Promise<Git>;
  readonly #requests: Requests;
  readonly #settings: HostSettings;
  readonly forecast: Forecast;
  #desk: Desk | undefined;
  /** Whether the window has read what it reads once connected, and has opened a project, for a desk attached later to catch up. */
  #connectedOnce = false;
  #watchedOnce = false;
  /** Each repository's status, in a project folder of several. */
  readonly repoReads: RepoReads;

  /** Names this window to the host, for as long as the page is open. */
  readonly windowId = crypto.randomUUID();

  /** machine names the machine until its hello does, as a remote device knows it from pairing. */
  constructor(transport: Transport, storage: Storage = memoryStorage(), px: number | Viewport = 1440, machine?: string) {
    this.transport = transport;
    this.#machine = machine;
    this.#remote = machine !== undefined;
    this.storage = storage;
    // A device that opened a project before it kept which release's notes it
    // was offered has used Flockdeck before: an update, not a first install.
    this.#usedBefore = storage.getItem("flockdeck.project") !== null;
    this.buffers = new Buffers(transport, (e) => errorText(e, this.machine));
    const width = widthClass(px);
    this.store = createStore<State>({
      conn: transport.state, everConnected: false, projects: undefined, projectId: undefined, checkout: "", repos: undefined, repo: "", changesRepo: undefined, repoStatus: {}, collapsedRepos: new Set(),
      sessions: undefined, status: undefined, layout: emptyLayout(), width,
      panes: undefined,
      reviewCheckout: "",
      dockView: "problems", replaceSearch: { kind: "replace" }, dockTerms: [], dockActive: undefined, signinTerm: undefined, claude: undefined, runs: [], runsUnreadable: undefined, lastRun: undefined, command: undefined, dialog: undefined, toast: undefined, whatsNew: undefined, stateNotices: [], notices: [], selectInFiles: undefined, todoScope: "project",
      requests: [], requestsRead: false, answers: {}, notify: readSettings(storage), screenReader: storage.getItem(screenReaderKey) === "on",
      cursor: undefined, usage: undefined, providers: undefined, treeTick: 0, settings: defaults, settingsPage: "general", recording: false, gitBusy: undefined, relayDown: undefined, quit: false, fullIde: false, ...noCommit(),
    });
    const store = this.store;
    // Each notice shown is kept for the Notifications dialog.
    let shown: Toast | undefined;
    this.#offs.push(
      store.subscribe(() => {
        const { toast, notices } = store.get();
        if (toast === shown) return;
        shown = toast;
        if (!toast) return;
        const notice = { text: toast.text, at: new Date(), sessionId: toast.sessionId };
        // A notice that grew to name another session takes the place of the one it grew from.
        const grew = (toast.burst?.length ?? 0) > 1 && !!notices[0]?.sessionId && toast.burst!.includes(notices[0].sessionId);
        store.set({ notices: grew ? [notice, ...notices.slice(1)] : addNotice(notices, notice) });
      }),
    );
    const readOnly = () => this.readOnly;
    const say = (text: string) => this.say(text);
    const attempt = (action: () => Promise<unknown>) => this.attempt(action);
    const failed = (what: string, e: unknown) => this.#failed(what, e);
    this.repoReads = new RepoReads({
      store, transport,
      root: () => this.project?.root ?? "",
      shown: () => this.#showingAll > 0,
      machine: () => this.machine,
      // The status git's own repository is shown with.
      read: (repo, status) => {
        if (this.grouped() && repo === this.#currentRepo()) this.store.set({ status, statusError: undefined });
      },
    });
    this.#gitOf = () =>
      (this.#gitLoaded ??= import("../changes/git.ts").then(
        ({ Git }) => new Git({ store, transport, storage, readOnly, say, machine: () => this.machine, gitCheckout: () => this.gitCheckout(), closeTab: (id) => this.closeIfOpen(id), open: (tab) => this.open(tab) }),
      ));
    this.#requests = new Requests({ store, transport, failed });
    this.#settings = new HostSettings({ store, transport, attempt, failed, say });
    this.forecast = new Forecast({ transport, watchOnly: () => this.watchOnly, machine: () => this.machine, repos: () => this.#repoPaths() });
    this.#offs.push(
      keepCommitDraft(store, storage, (s) => this.#draftPlace(s)),
      transport.watchState((conn) => this.#connection(conn)),
      transport.pipeline?.(() => this.#firstReads()) ?? (() => {}),
      transport.on("host.notice", (n) => {
        if (n.kind === "offline") this.store.set({ relayDown: n.message === "" ? undefined : n.message === "refused" ? "refused" : "unreachable" });
        else if (n.kind === "updateReady") this.say(n.message);
      }),
      transport.on("settings.changed", (s) => this.#settings.changed(s)),
      transport.on("session.changed", (s) => this.#session(s)),
      transport.on("usage.changed", (usage) => this.#setUsage(this.#usage.ask(), usage)),
      transport.on("providers.changed", (providers) => this.store.set({ providers })),
      transport.on("request.opened", (r) => this.#requests.changed(r)),
      transport.on("request.changed", (r) => this.#requests.changed(r)),
      transport.on("session.exited", (e) => void this.#exited(e.id)),
      transport.on("files.changed", (e) => {
        if (e.projectId !== this.state.projectId) return;
        const checkout = e.checkout ?? "";
        const read = e.paths.map((path) => this.buffers.changedOnDisk(fileKey({ projectId: e.projectId, checkout, path })));
        // A file renamed on disk, as an agent's shell does, goes with its tab.
        void Promise.all(read).then(() => this.#followRenames(e.projectId, checkout, e.paths));
        this.store.set((s) => ({ treeTick: s.treeTick + 1 }));
        // In a folder of repositories, only those holding the files are read
        // again: by path for the project folder's own files, by folder for
        // a repository's. A worktree's files are no repository's here.
        if (sameCheckout(e.checkout ?? "", "", this.project?.root ?? "")) this.repoReads.paths(e.paths);
        else this.repoReads.checkout({ projectId: e.projectId, checkout: e.checkout });
        this.#statusSoon();
        // Only the repositories whose trees hold the files are compared again.
        const base = e.checkout || this.project?.root;
        this.forecast.soon(base ? { folders: e.paths.map((p) => repoFolder(base, p)) } : undefined);
      }),
      transport.on("vcs.changed", (e) => {
        if (e.projectId !== this.state.projectId) return;
        this.repoReads.checkout(e);
        this.#statusSoon();
        this.forecast.changed(e.projectId, { repo: e.repo, folders: e.checkout ? [e.checkout] : undefined });
      }),
      transport.on("vcs.repos", (e) => {
        if (e.projectId !== this.state.projectId) return;
        void this.loadRepos(e.projectId).then(() => {
          void this.refreshStatus();
          void this.forecast.load(e.projectId);
        });
      }),
    );
    this.#offs.push(this.#closeSettledCompares(), followFavicon(this.store), followBadge(this.store), followTitle(this.store, globalThis.document, () => (this.#remote ? this.machine : undefined)), this.#tellNewClashes(), this.#quietWhileHidden(), this.#followRecentSessions());
    if (transport.state.status === "connected") this.#connection(transport.state);
  }

  /** Whether the window is hidden and has gone quiet (whileHidden). */
  #quiet = false;
  /** Offers a reload when a quiet window is shown again after an update. */
  #offerReload = offerReload((text, action) => this.say(text, action));
  /** Settles when a quiet window is shown again. */
  #shown: { promise: Promise<void>; resolve: () => void } | undefined;

  /** Undefined while the window is not quiet; else settles when it is shown again. */
  whenShown(): Promise<void> | undefined {
    return this.#shown?.promise;
  }

  /**
   * A window hidden for a while is sent only the events it still shows: the
   * sessions and requests, whose waiting count is in its title, icon and
   * badge and in its notifications, and the host's notices. Shown again, it
   * names every event again and reads everything again, as after a
   * reconnect: what has not changed comes back as the same. It also offers a
   * reload if Flockdeck was updated meanwhile.
   */
  #quietWhileHidden(page: ShownPage | undefined = globalThis.document): () => void {
    const narrow = this.transport.narrow?.bind(this.transport);
    if (!page || !narrow) return () => {};
    return whileHidden(page, {
      quiet: () => {
        this.#quiet = true;
        holdViews();
        let resolve = () => {};
        const promise = new Promise<void>((r) => (resolve = r));
        this.#shown = { promise, resolve };
        narrow(["session.changed", "session.exited", "request.opened", "request.changed", "host.notice"]);
      },
      loud: () => {
        this.#quiet = false;
        releaseViews();
        this.#shown?.resolve();
        this.#shown = undefined;
        narrow(undefined);
        if (this.state.conn.status === "connected") void this.reload();
        void this.#offerReload();
      },
    });
  }

  dispose(): void {
    if (this.#quiet) releaseViews();
    void this.#gitLoaded?.then((g) => g.dispose());
    this.forecast.dispose();
    for (const t of this.#settling.values()) clearTimeout(t);
    this.#desk?.dispose();
    this.#offs.forEach((off) => off());
    this.#termGone.forEach((l) => l());
  }

  /** The desktop window's own models. Only the desktop window, which attaches them, may use this. */
  get desk(): Desk {
    if (!this.#desk) throw new Error("The desk is attached by the desktop window (attachDesk) before it is used.");
    return this.#desk;
  }

  /**
   * Attaches the desktop window's models, made by make, once. The desk then
   * reads what this window has already read for itself.
   */
  attachDesk(make: (host: DeskHost) => Desk): Desk {
    if (this.#desk) return this.#desk;
    const desk = make({
      store: this.store, transport: this.transport, storage: this.storage, buffers: this.buffers,
      readOnly: () => this.readOnly,
      watchOnly: () => this.watchOnly,
      say: (text) => this.say(text),
      attempt: (action) => this.attempt(action),
      failed: (what, e) => this.#failed(what, e),
      here: () => this.here(),
      activeTab: () => this.activeTab(),
      project: () => this.project,
      open: (tab) => this.open(tab),
      showDock: (view) => this.showDock(view),
      dockTerminal: (t, earlier) => this.#dockTerminal(t, earlier),
      replaceProject: (p) => this.replaceProject(p),
      fileRef: (tab) => this.fileRef(tab),
      tabClosed: (tab) => this.#tabClosed(tab),
      dropTerminal: (id) => this.#dropTerminal(id),
    });
    this.#desk = desk;
    desk.enter(this.state.projectId);
    if (this.#connectedOnce) void desk.connected();
    if (this.#watchedOnce) void desk.watch();
    return desk;
  }

  /** Called with a terminal's id once it is closed, and with none when the window is. */
  onTerminalGone(listener: (id?: string) => void): void {
    this.#termGone.add(listener);
  }

  #dropTerminal(id: string | undefined): void {
    if (id) this.#termGone.forEach((l) => l(id));
  }

  /** Puts a terminal in the dock and shows it there, in place of earlier. */
  #dockTerminal(t: Terminal, earlier: string | undefined): void {
    this.store.set((s) => ({ dockTerms: [...s.dockTerms.filter((x) => x.id !== earlier), t], dockActive: t.id }));
    if (earlier) this.#dropTerminal(earlier);
  }

  get state(): State {
    return this.store.get();
  }

  get readOnly(): boolean {
    const c = this.state.conn;
    return c.status !== "connected" || c.hello.role !== "owner";
  }

  /** Why a button that changes something is disabled, or nothing. */
  get whyReadOnly(): string | undefined {
    if (this.watchOnly) return ownerOnly;
    return this.readOnly ? "Not connected" : undefined;
  }

  get watchOnly(): boolean {
    const c = this.state.conn;
    return c.status === "connected" && c.hello.role !== "owner";
  }

  get machine(): string {
    const c = this.state.conn;
    return c.status === "connected" ? c.hello.machine : (this.#machine ?? "this computer");
  }
  #machine: string | undefined;
  /** Whether the window reaches its host from another device, through the relay. */
  #remote = false;
  readonly #usedBefore: boolean;

  get project(): Project | undefined {
    return this.state.projects?.find((p) => p.id === this.state.projectId);
  }

  /**
   * Saves a file the user asked to save. In a project that formats on save,
   * a file with changes is reformatted first; one its server cannot format
   * is saved as it is, and why is said.
   */
  async save(key: string): Promise<boolean> {
    const b = this.buffers.get(key);
    if (b && isDirty(b) && this.state.projects?.find((p) => p.id === b.ref.projectId)?.formatOnSave) {
      try {
        await this.#desk?.format(b.ref);
      } catch (e) {
        this.say(`Not formatted: ${errorText(e, this.machine)}`);
      }
    }
    const saved = await this.buffers.save(key);
    if (saved && b) this.#desk?.saved(b.ref.projectId);
    if (saved) this.statusNow();
    return saved;
  }

  /** Puts a project the host changed in the list in place of its old self. */
  replaceProject(changed: Project): void {
    this.store.set((s) => ({ projects: s.projects?.map((x) => (x.id === changed.id ? changed : x)) }));
  }

  #connection(conn: ConnectionState): void {
    this.store.set({ conn });
    if (conn.status !== "connected") return;
    this.#machine = conn.hello.machine;
    // The host says again if it is still offline.
    this.store.set({ everConnected: true, relayDown: undefined, quit: false });
    // Events are not replayed, so everything is read again.
    void this.reload();
    void this.#offerWhatsNew(conn.hello.version);
    void this.#loadStateNotices();
  }

  /** After an update, the first window to connect offers the release's notes, once on each device. */
  async #offerWhatsNew(version: string): Promise<void> {
    if (!offer(storedSeen(this.storage), versionName(version), this.#usedBefore)) return;
    const notes = await this.transport.call("app.whatsNew", {}).catch(() => undefined);
    if (notes?.notes) this.store.set({ whatsNew: { ...notes, offered: true } });
  }

  /** Reads the state files the host moved aside, which only an Owner is told of. A host from before them has none. */
  async #loadStateNotices(): Promise<void> {
    if (this.watchOnly) return this.store.set({ stateNotices: [] });
    const list = await this.transport.call("state.notices", {}).catch(() => undefined);
    this.store.set({ stateNotices: list?.notices ?? [] });
  }

  /** Puts a state notice away for good: no window shows it again. */
  async dismissStateNotice(path: string): Promise<void> {
    await this.attempt(async () => {
      await this.transport.call("state.dismiss", { path });
      this.store.set((s) => ({ stateNotices: s.stateNotices.filter((n) => n.path !== path) }));
    });
  }

  /** Shows a file the host moved aside in this computer's file manager. */
  revealStateNotice(path: string): Promise<boolean> {
    return this.attempt(() => this.transport.call("state.reveal", { path }));
  }

  /** Reads the notes of the release the host runs; a host that has none gives empty notes. */
  async loadWhatsNew(): Promise<void> {
    const notes = await this.transport.call("app.whatsNew", {}).catch(() => ({ version: "", notes: "" }));
    this.store.set((s) => ({ whatsNew: { ...notes, offered: s.whatsNew?.offered ?? false } }));
  }

  /** Opens the release's notes in a tab, and puts the notice away. */
  showWhatsNew(): void {
    this.dismissWhatsNew();
    this.open({ kind: "whatsNew" });
    if (!this.state.whatsNew) void this.loadWhatsNew();
  }

  dismissWhatsNew(): void {
    this.store.set((s) => ({ whatsNew: s.whatsNew && { ...s.whatsNew, offered: false } }));
  }

  /**
   * The reads reload makes that any role may, sent behind hello: the lists,
   * and the git of the project it opens. Those that depend on the role, and
   * events.want, wait for hello's answer.
   */
  #firstReads(): PipelinedRead[] {
    const reads: PipelinedRead[] = [
      { method: "projects.list", params: {} },
      { method: "sessions.list", params: {} },
      { method: "usage.get", params: {} },
      { method: "requests.list", params: {} },
    ];
    const projectId = this.state.projectId ?? this.storage.getItem("flockdeck.project") ?? undefined;
    if (projectId) reads.push({ method: "vcs.repos", params: { projectId } }, { method: "vcs.status", params: { projectId, checkout: this.gitCheckout() } });
    return reads;
  }

  // Over the relay each round trip is tens to hundreds of ms, so the reads
  // that do not need each other's answers are sent together.
  async reload(): Promise<void> {
    await this.attempt(async () => {
      const wanted = this.state.projectId ?? this.storage.getItem("flockdeck.project") ?? undefined;
      // The project open last is read while the list is on its way; the list
      // then says whether it is still there.
      // What fails meanwhile is held until the list says, as a project that
      // was removed fails each of its reads.
      if (wanted !== undefined) this.#held ??= [];
      const early = wanted === undefined ? undefined : this.#openProject(wanted);
      // Its failure is said where it is awaited, if it is.
      early?.catch(() => undefined);
      const opened = async () => {
        const { projects } = await this.transport.call("projects.list", {}).catch((e: unknown) => {
          this.#sayHeld(true);
          throw e;
        });
        const id = projects.some((p) => p.id === wanted) ? wanted : projects[0]?.id;
        this.store.set({ projects });
        if (early && id === wanted) {
          this.#sayHeld(true);
          return early;
        }
        // The removed project's reads are let finish, and what they could
        // not find is not said.
        await early?.catch(() => undefined);
        this.#sayHeld(false);
        await this.#openProject(id);
      };
      const sessions = async () => {
        // A session ended while this window was away sent its event to no one.
        const before = this.state.sessions ?? [];
        await this.loadSessions();
        const now = this.state.sessions;
        if (now) for (const s of before) if (!now.some((x) => x.id === s.id)) this.#gone(s.id, s.termId);
      };
      // What was open is read again: the open folders, and each open file
      // in case it changed on disk while this window was away. Read with the
      // watch, not after it, for the first screen; read once more after it,
      // as a change between a read and the watch starting has no event.
      this.#readOpenAgain();
      this.#connectedOnce = true;
      await Promise.all([
        opened(),
        sessions(),
        this.#checkSignIn(),
        this.#readUsage(),
        // A view that shows the list says why it could not be read.
        this.readProviders().catch(() => undefined),
        // Only an owner may read them; a watcher keeps the defaults.
        this.watchOnly ? undefined : this.#settings.read(),
        this.#desk?.connected(),
        this.#requests.load(),
      ]);
    });
  }

  /**
   * Reads the providers again. A watch-only device and a host older than
   * providers have none to read. A read that fails keeps the last list and
   * rejects, for a view that says why.
   */
  async readProviders(): Promise<void> {
    if (this.watchOnly || !hostHas(this, "providers")) return;
    // Views that ask at once share the one call.
    this.store.set({ providers: await shared(this.transport, "providers.list", () => this.transport.call("providers.list", {})) });
  }

  async setStatusLine(on: boolean): Promise<void> {
    await this.attempt(async () => {
      const take = this.#usage.ask();
      this.#setUsage(take, await this.transport.call("usage.setStatusLine", { on }));
    });
  }

  // A usage.changed that comes while a read is on its way is newer than its answer.
  #usage = ordered();

  #readUsage(): Promise<void> {
    const take = this.#usage.ask();
    return this.transport.call("usage.get", {}).then(
      (usage) => this.#setUsage(take, usage),
      () => this.#setUsage(take, undefined),
    );
  }

  #setUsage(take: () => boolean, usage: State["usage"]): void {
    if (take()) this.store.set({ usage });
  }

  /** Lists a session the host has just started or resumed, so it can be
   * opened before its event or a fresh list arrives. One already listed is
   * left as it is: what the host sent since is newer. */
  keepSession(s: Session): void {
    this.store.set((st) => (st.sessions?.some((x) => x.id === s.id) ? {} : { sessions: [...(st.sessions ?? []), s] }));
  }

  // Sessions changed while a list read is on its way, one map for each read.
  #changedDuringList = new Set<Map<string, Session>>();
  #lists = ordered();

  /** Reads the list again. A session that changed while the read was on its
   * way keeps the change: the host may have read the list before it, and its
   * answer comes after the event. Answers can also come out of order, as a
   * patched one is checked before it is used: one older than the list shown
   * is left. */
  async loadSessions(): Promise<void> {
    const changed = new Map<string, Session>();
    this.#changedDuringList.add(changed);
    const take = this.#lists.ask();
    try {
      await this.attempt(async () => {
        const { sessions } = await this.transport.call("sessions.list", {});
        if (!take()) return;
        const listed = sessions.map((s) => changed.get(s.id) ?? s);
        const missed = [...changed.values()].filter((s) => !sessions.some((x) => x.id === s.id));
        this.store.set({ sessions: [...listed, ...missed] });
      });
    } finally {
      this.#changedDuringList.delete(changed);
    }
  }

  // An ended session leaves the list, and its tabs go with it. One whose
  // process stopped by itself stays listed, with its terminal.
  async #exited(id: string): Promise<void> {
    const termId = this.state.sessions?.find((s) => s.id === id)?.termId;
    // A read on its way must not bring it back from a change it had before.
    for (const during of this.#changedDuringList) during.delete(id);
    await this.loadSessions();
    if (!this.state.sessions || this.state.sessions.some((s) => s.id === id)) return;
    this.#gone(id, termId);
  }

  /** A notification about sessions that have all moved on says nothing true: it is taken back. */
  #dealtWith(id: string): void {
    this.#alerted.delete(id);
    if (!this.#alerted.size) this.notifier.clear?.();
  }

  #gone(id: string, termId: string | undefined): void {
    this.#dropTerminal(termId);
    if (this.#alerted.has(id)) this.#dealtWith(id);
    this.#desk?.tabs.sessionGone(id);
    // A notice about it would open a session that is no longer there.
    if (this.state.toast?.sessionId === id) this.#noticeStillWaiting();
  }

  #session(changed: Session): void {
    const old = this.state.sessions?.find((x) => x.id === changed.id);
    // The host leaves the files touched out while they are as they were.
    const s = changed.filesTouched || !old ? changed : { ...changed, filesTouched: old.filesTouched };
    for (const during of this.#changedDuringList) during.set(s.id, s);
    this.store.set((state) => ({
      sessions: old ? state.sessions!.map((x) => (x.id === s.id ? s : x)) : [...(state.sessions ?? []), s],
    }));
    // A restarted session has a new terminal.
    if (old && old.termId !== s.termId) this.#dropTerminal(old.termId);
    // A notice that it is waiting is wrong once it has been answered.
    const toast = this.state.toast;
    if (s.state !== "waiting" && toast?.waiting && (toast.sessionId === s.id || toast.burst?.includes(s.id))) this.#noticeStillWaiting();
    const { notify } = this.state;
    const waiting = s.state === "waiting" && old?.state !== "waiting";
    // A turn that ended by itself, only if asked for: most turns end so. A
    // helper's is its work done, which is told unless turned off.
    const ended = old?.state === "working" && (s.state === "idle" || s.state === "finished");
    const finished = ended && (s.parentId ? notify.helpers : notify.finished);
    // A session that ran out waits for the person, as a waiting one does.
    const limited = s.state === "limited" && old?.state !== "limited";
    // A helper back at work: its turn's end was its lead's to read, and a
    // notice that it finished is wrong now.
    if (s.state !== "idle" && s.state !== "finished") this.#notFinished(s.id);
    if (finished && s.parentId) {
      // Most of a helper's turns end with its lead sending the next at once:
      // told only if it is still done a moment later.
      clearTimeout(this.#settling.get(s.id));
      this.#settling.set(
        s.id,
        setTimeout(() => {
          this.#settling.delete(s.id);
          const now = this.state.sessions?.find((x) => x.id === s.id);
          if (now && (now.state === "idle" || now.state === "finished")) this.#tell(now, "finished");
        }, this.helperSettleMs),
      );
    } else if (waiting || finished || limited) {
      this.#tell(s, waiting ? "waiting" : limited ? "limited" : "finished");
    } else if (this.#alerted.get(s.id) !== undefined && this.#alerted.get(s.id) !== s.state) {
      this.#dealtWith(s.id);
    }
    // A quiet window reads git again when it is shown.
    if (!this.#quiet && mayMoveGit(old, s, this.state.projectId, this.state.checkout || this.project?.root)) this.#statusSoon();
  }

  /** How long a helper whose turn ended must stay done before it is told, in ms. */
  helperSettleMs = 20_000;
  #settling = new Map<string, ReturnType<typeof setTimeout>>();

  /** Takes a session back out of a notice that it finished, and holds no more for it. */
  #notFinished(id: string): void {
    clearTimeout(this.#settling.get(id));
    this.#settling.delete(id);
    const toast = this.state.toast;
    if (!toast || toast.waiting || !this.#burst || this.#burst.kind !== "finished" || toast.burst !== this.#burst.ids || !toast.burst.includes(id)) return;
    const at = this.#burst.ids.indexOf(id);
    const left: Burst = { ...this.#burst, ids: this.#burst.ids.filter((_, i) => i !== at), names: this.#burst.names.filter((_, i) => i !== at) };
    this.#burst = left;
    if (left.ids.length === 0) return this.store.set({ toast: undefined });
    const one = left.ids.length === 1;
    this.store.set({ toast: { ...toast, text: one ? `${left.names[0]} has finished` : burstText(left), sessionId: left.ids[0], burst: left.ids, review: undefined } });
  }

  /** Tells of session s that it waits, ran out or finished: a notice, or a screen reader when it is on screen, and the system's notification when away. */
  #tell(s: Session, kind: "waiting" | "limited" | "finished"): void {
    const { notify } = this.state;
    const waiting = kind === "waiting";
    const limited = kind === "limited";
    const visible = this.visibleSessions().includes(s.id);
    // Reviewing a branch reads its merge, which needs an Owner.
    const review = !waiting && !limited && !this.watchOnly && this.#ownBranch(s);
    const text = waiting ? waitingText(s) : limited ? limitedText(s) : review ? `${s.name} has finished: review its branch to merge it or ask for changes` : `${s.name} has finished`;
    const now = Date.now();
    if (notify.inApp && !visible) {
      // Joins the notice on screen if it is one of the same kind from moments ago.
      const last = this.#burst && this.state.toast?.burst === this.#burst.ids ? this.#burst : undefined;
      const b = (this.#burst = joinBurst(last, waiting ? "waiting" : limited ? "limited" : "finished", s, now));
      const many = b.ids.length > 1;
      this.store.set({
        toast: { title: "Flockdeck", text: many ? burstText(b) : text, sessionId: many ? b.ids[0] : s.id, waiting, burst: b.ids, ...(review && !many && { review }) },
      });
    } else if (visible) {
      // On screen it needs no notice, but a screen reader may be reading
      // another part of the window: it is told, those of a burst in one.
      const b = (this.#spoken = joinBurst(this.#spoken, waiting ? "waiting" : limited ? "limited" : "finished", s, now));
      announce(b.ids.length > 1 ? burstText(b) : text);
    }
    const away = !visible || globalThis.document?.visibilityState === "hidden";
    // One system notification for a burst: the text is the same each time.
    if (notify.browser && away && !this.notifier.byApp) {
      if (mayAlert(this.#lastAlert, now) && this.notifier.show(() => this.showSession(s.id))) {
        this.#lastAlert = now;
        this.#alerted = new Map([[s.id, s.state]]);
      } else if (this.#alerted.size) this.#alerted.set(s.id, s.state);
    }
  }

  /**
   * Tells two worktrees newly predicted to conflict, as the forecast finds
   * them, while the sessions in them can still change course. The forecast
   * first read for a project tells nothing: those clashes are not news.
   */
  /** The sessions shown in front, newest first, as the command box offers them to switch back to. */
  #recentSessions: string[] = [];

  recentSessions(): readonly string[] {
    return this.#recentSessions;
  }

  #followRecentSessions(): () => void {
    return this.store.subscribe(() => {
      const tab = this.state.layout.groups.length ? this.activeTab() : undefined;
      if (tab?.kind !== "session" || this.#recentSessions[0] === tab.sessionId) return;
      this.#recentSessions = [tab.sessionId, ...this.#recentSessions.filter((id) => id !== tab.sessionId)].slice(0, 20);
    });
  }

  #tellNewClashes(): () => void {
    let seen: ForecastState = {};
    return this.forecast.store.subscribe(() => {
      const now = this.forecast.store.get();
      const before = seen.projectId === now.projectId ? seen.list : undefined;
      if (now.list) seen = now;
      else if (seen.projectId !== now.projectId) seen = {};
      const clashes = now.list ? newClashes(before, now.list) : [];
      // A session waiting for an answer is the more urgent notice; the clash
      // stays on the rows and in the status bar.
      if (clashes.length === 0 || !this.state.notify.inApp || this.state.toast?.waiting) return;
      const trees = this.state.width === "phone" ? undefined : { label: "Worktrees", run: () => this.open({ kind: "trees" }) };
      this.say(newClashText(now.list!, clashes), trees);
    });
  }

  /** Whether helper s works in a folder of its own, not its parent's, so its branch is there to review. */
  #ownBranch(s: Session): boolean {
    if (!s.parentId) return false;
    const parent = this.state.sessions?.find((x) => x.id === s.parentId);
    return !sameCheckout(s.checkout, parent?.checkout ?? "", this.project?.root ?? "");
  }

  /** Review of the branch session id works on, in the session's project and folder. */
  reviewSession(id: string): void {
    const s = this.state.sessions?.find((x) => x.id === id);
    if (s) this.toSessionFolder(s, () => this.showReview(s.checkout));
  }

  /**
   * The notice names the latest session still waiting that is not on screen,
   * if any: one notice is shown at a time, so the one it replaced would
   * otherwise be lost when the later one is answered.
   */
  #noticeStillWaiting(): void {
    const visible = this.visibleSessions();
    const s = this.state.notify.inApp ? waiting(this.state.sessions ?? []).filter((x) => !visible.includes(x.id)).at(-1) : undefined;
    this.store.set({ toast: s && { title: "Flockdeck", text: waitingText(s), sessionId: s.id, waiting: true } });
  }

  /** Sends a device's decision. What came of it arrives with the request. */
  answer(id: string, mine: Answered, extra?: AnswerExtra): Promise<void> {
    return this.#requests.answer(id, mine, extra);
  }

  /** Turns terminals' screen reader mode on or off on this device. */
  setScreenReader(on: boolean): void {
    if (on) this.storage.setItem(screenReaderKey, "on");
    else this.storage.removeItem(screenReaderKey);
    this.store.set({ screenReader: on });
  }

  setNotify(patch: Partial<NotifySettings>): void {
    const notify = { ...this.state.notify, ...patch };
    writeSettings(this.storage, notify);
    this.store.set(notify.inApp ? { notify } : { notify, toast: undefined });
  }

  /** Enters project id, or reads the open one again. */
  #openProject(id: string | undefined): Promise<void> {
    return id === this.state.projectId ? this.#watchProject() : this.#enter(id);
  }

  #enter(id: string | undefined): Promise<void> {
    const layout = this.#desk?.tabs.load(id) ?? emptyLayout();
    // First, so the files of the new layout count for its own project.
    this.#desk?.enter(id);
    // The checkout Review shows is a folder of the project that was open.
    this.repoReads.forget();
    this.store.set({ projectId: id, checkout: "", repos: undefined, repo: "", changesRepo: undefined, collapsedRepos: new Set(), reviewCheckout: "", layout, status: undefined, ...noCommit(), commitMessage: commitDraft(this.storage, this.#draftPlace({ ...this.state, projectId: id, checkout: "", repo: "" })), dockTerms: [], dockActive: undefined });
    if (id) this.storage.setItem("flockdeck.project", id);
    return this.#watchProject();
  }

  // A host that restarted has no sign-in terminal, so the tab drops its old
  // one and offers Start sign-in again. If the terminals cannot be listed, the
  // tab stays as it is and the reload goes on.
  async #checkSignIn(): Promise<void> {
    const id = this.state.signinTerm;
    if (!id) return;
    let terminals;
    try {
      ({ terminals } = await this.transport.call("term.list", { projectId: "" }));
    } catch {
      return;
    }
    if (this.state.signinTerm !== id || terminals.some((t) => t.id === id)) return;
    this.store.set({ signinTerm: undefined });
    this.#dropTerminal(id);
  }

  // Each read stands alone, so they go together.
  async #watchProject(): Promise<void> {
    this.#watchedOnce = true;
    const { projectId, checkout } = this.state;
    void this.forecast.load(projectId);
    await Promise.all([
      // A folder of repositories has its git read again once they are known.
      projectId &&
        this.loadRepos(projectId).then((several) => {
          if (!several) return;
          void this.forecast.load(projectId);
          return this.refreshStatus();
        }),
      this.#desk?.watch(),
      projectId &&
        !this.watchOnly &&
        this.transport.call("files.watch", { projectId, checkout }).then(
          () => this.#readOpenAgain(),
          (e) => this.#failed("Reload the page to see changes on disk", e),
        ),
      projectId && this.refreshStatus(),
    ]);
  }

  // Reads the open folders and files again; a file that has not changed
  // comes back as the same.
  #readOpenAgain(): void {
    this.store.set((s) => ({ treeTick: s.treeTick + 1 }));
    for (const key of Object.keys(this.buffers.store.get().all)) void this.buffers.changedOnDisk(key);
  }

  /** Reads git's status without waiting out the gap kept while agents write: the user is looking. */
  statusNow(): void {
    void this.#gitOf().then((g) => g.statusNow());
  }

  refreshStatus(): Promise<void> {
    return this.#gitOf().then((g) => g.refreshStatus());
  }

  /** Reads the project's repositories, and says whether the folder holds several. */
  async loadRepos(projectId: string): Promise<boolean> {
    try {
      const { repos } = await this.transport.call("vcs.repos", { projectId });
      if (this.state.projectId !== projectId) return false;
      this.store.set({ repos });
      this.repoReads.keep(repos);
      // A repository picked that is gone leaves every repository shown.
      const { changesRepo } = this.state;
      if (changesRepo !== undefined && !repos.some((r) => r.path === changesRepo)) this.setChangesRepo(undefined);
      if (this.#showingAll > 0) this.repoReads.all();
      return severalRepos(repos);
    } catch {
      if (this.state.projectId === projectId) this.store.set({ repos: [] });
      return false;
    }
  }

  /** The paths of the project's repositories in its folder, when it holds several. */
  #repoPaths(): string[] | undefined {
    const { repos } = this.state;
    return severalRepos(repos) ? repos.map((r) => r.path) : undefined;
  }

  /**
   * The checkout git works on: the one open, or in a project folder that
   * holds repositories, the folder of the repository picked.
   */
  /**
   * Where a commit message draft is kept. The main checkout is "", however it
   * was chosen: a page opening again has it before it knows the project's folder.
   */
  #draftPlace(s: Pick<State, "projectId" | "checkout" | "repo" | "projects">): DraftPlace {
    const root = s.projects?.find((p) => p.id === s.projectId)?.root;
    return { projectId: s.projectId, checkout: s.checkout === root ? "" : s.checkout, repo: s.repo };
  }

  gitCheckout(): string {
    const { checkout, repos, repo } = this.state;
    const root = this.project?.root;
    if (checkout || !root || !severalRepos(repos)) return checkout;
    const r = chosenRepo(repos, repo);
    return r ? repoFolder(root, r.path) : "";
  }

  /**
   * The status of checkout, as a view of it reads its changes: the status git
   * works on, or in a folder of several repositories, the status Changes read
   * of the repository at checkout when that is another.
   */
  statusOf(checkout: string): StatusResult | undefined {
    const { repos, repoStatus, status } = this.state;
    const r = severalRepos(repos) ? repoAtFolder(repos, this.project?.root ?? "", checkout) : undefined;
    if (r && checkout !== this.gitCheckout()) return repoStatus[r.path]?.status;
    return typeof status === "object" ? status : undefined;
  }

  /**
   * The checkout the Review pane shows: the one Review was opened on, else,
   * in a folder of several repositories, the repository git works on, since
   * the folder itself is none.
   */
  reviewAt(): string {
    const { reviewCheckout, repos } = this.state;
    return reviewCheckout || !severalRepos(repos) ? reviewCheckout : this.gitCheckout();
  }

  /** Where git finds path of checkout, as a file's history and blame ask it; none for a file in no repository. */
  gitFile(checkout: string, path: string): GitFile | undefined {
    return gitFile(this.state.repos, this.project?.root ?? "", checkout, path);
  }

  /**
   * Whether git reports a conflict in file path of checkout, as Files and the
   * editor name it: from the status read of the repository that holds it, its
   * group's or the one git works on, compared in that repository's own terms.
   */
  conflicted(checkout: string, path: string): boolean {
    const f = this.gitFile(checkout, path);
    if (!f) return false;
    const { status, repos, repoStatus } = this.state;
    const root = this.project?.root ?? "";
    const repo = !checkout && severalRepos(repos) ? repoOfPath(repos, path) : undefined;
    const read = [repo && repoStatus[repo.path]?.status, typeof status === "object" ? status : undefined].find((s) => s && sameCheckout(s.checkout.path, f.checkout, root));
    return !!read && read.changes.some((c) => c.conflict && c.path === f.path);
  }

  /** The file of the project that path of checkout is, as Files and the editor name it. */
  projectFile(checkout: string, path: string): GitFile {
    return projectFile(this.state.repos, this.project?.root ?? "", checkout, path);
  }

  /** Makes repository repo of the project folder the one git works on. */
  setRepo(repo: string): void {
    if (repo === this.state.repo) return;
    this.store.set({ repo, status: undefined, ...noCommit(), commitMessage: commitDraft(this.storage, this.#draftPlace({ ...this.state, repo })) });
    void this.refreshStatus();
  }

  // Git follows the file opened into its repository, unless a commit is being
  // written or Changes shows one repository picked.
  #followRepo(path: string): void {
    const { repos, commitMessage, unchecked, amending, changesRepo } = this.state;
    if (!severalRepos(repos) || commitMessage.trim() || unchecked.size > 0 || amending || changesRepo !== undefined) return;
    const r = repoOfPath(repos, path);
    if (r) this.setRepo(r.path);
  }

  /** The repository git works on, in a folder of several. */
  #currentRepo(): string {
    const { repos, repo } = this.state;
    return severalRepos(repos) ? (chosenRepo(repos, repo)?.path ?? "") : "";
  }

  /** Whether Changes shows every repository of the project folder, grouped. */
  grouped(): boolean {
    const { repos, checkout, changesRepo } = this.state;
    return severalRepos(repos) && checkout === "" && changesRepo === undefined;
  }

  #showingAll = 0;

  /**
   * Whether git's status comes from the reads of every repository, which run
   * while Changes shows them all. With Changes closed it is read on its own,
   * as the changed-line marks and the tabs' conflict marks still need it.
   */
  #statusFromReads(): boolean {
    return this.grouped() && this.#showingAll > 0;
  }

  // The phone shows git's status only in Review. Elsewhere it is not read
  // again for each change an agent makes: over the relay each read costs
  // the phone a wake of its radio, and the host a run of git. Review reads
  // it when it opens.
  #statusOnDemand = 0;
  #statusShown = 0;

  /** Until the function returned is called, the status is read again after a change only while a view holds showStatus. */
  statusOnDemand(): () => void {
    this.#statusOnDemand++;
    return () => void this.#statusOnDemand--;
  }

  /** A view that shows git's status is open until the function returned is called. */
  showStatus(): () => void {
    this.#statusShown++;
    return () => void this.#statusShown--;
  }

  // Reads the status again after a change, unless the reads of every
  // repository give it or nothing open shows it.
  #statusSoon(): void {
    if (this.#statusFromReads() || (this.#statusOnDemand > 0 && this.#statusShown === 0)) return;
    void this.#gitOf().then((g) => g.refreshStatusSoon());
  }

  /** A view of every repository's changes is shown until the function returned is called. */
  showAllRepos(): () => void {
    this.#showingAll++;
    this.repoReads.all();
    return () => void this.#showingAll--;
  }

  /** Shows one repository in Changes, which git then works on, or with none every repository. */
  setChangesRepo(repo: string | undefined): void {
    if (repo === this.state.changesRepo) return;
    this.store.set({ changesRepo: repo, unchecked: new Set(), amending: undefined, gitError: undefined });
    if (repo !== undefined) this.setRepo(repo);
    else this.repoReads.all();
  }

  /** Opens or closes a repository's group in Changes; one opened is read if it has not been. */
  toggleRepo(repo: string): void {
    const collapsedRepos = new Set(this.state.collapsedRepos);
    const opening = collapsedRepos.delete(repo);
    if (!opening) collapsedRepos.add(repo);
    this.store.set({ collapsedRepos });
    if (opening && wantsRead(this.state.repoStatus[repo])) this.repoReads.read(repo);
  }

  /**
   * Commits checked changes of several repositories with the message being
   * written: one commit in each repository, as each repository's own.
   */
  async commitAll(checked: readonly RepoChange[]): Promise<void> {
    const { projectId, commitMessage: message, gitBusy, repoStatus } = this.state;
    const root = this.project?.root;
    if (!projectId || !root || this.readOnly || gitBusy || checked.length === 0 || !message.trim()) return;
    this.store.set({ gitBusy: "commit", gitError: undefined });
    const failed: string[] = [];
    const done = new Set<string>();
    const committed: string[] = [];
    for (const repo of new Set(checked.map((c) => c.repo))) {
      const mine = checked.filter((c) => c.repo === repo);
      try {
        await this.transport.call("vcs.commit", {
          projectId,
          checkout: repoFolder(root, repo),
          paths: mine.flatMap(({ change: c }) => (c.from ? [c.from, c.path] : [c.path])),
          message,
          expectedHead: repoStatus[repo]?.status?.head || undefined,
        });
        mine.forEach((c) => done.add(c.key));
        committed.push(repo);
      } catch (e) {
        const err = e as HostError;
        failed.push(`${visible(repo)}: ${err.code === "conflict" ? "The branch moved since it was shown. Check the changes and commit again." : withDetail(err, this.machine)}`);
      }
      this.repoReads.actedOn(repo);
    }
    if (done.size > 0) rememberMessage(this.storage, projectId, message);
    const unchecked = new Set([...this.state.unchecked].filter((k) => !done.has(k)));
    // When some repositories took the commit, the error says so: the message stays for the rest.
    const said = committed.length > 0 ? [`Committed to ${committed.map(visible).join(", ")}.`] : [];
    this.store.set({ gitBusy: undefined, unchecked, ...(failed.length === 0 ? { commitMessage: "" } : { gitError: [...said, ...failed].join("\n") }) });
  }

  /** The repositories a fetch, pull or push of every repository acts on: all to fetch, those behind to pull, those ahead to push. */
  reposTo(what: GitAction): string[] {
    const { repos, repoStatus } = this.state;
    if (!severalRepos(repos)) return [];
    if (what === "fetch") return repos.map((r) => r.path);
    return repos
      .filter((r) => {
        const c = repoStatus[r.path]?.status?.checkout;
        return !!c && (what === "push" ? c.ahead > 0 : c.behind > 0);
      })
      .map((r) => r.path);
  }

  /** Fetches, pulls or pushes each repository reposTo names, one after another, and says which failed. */
  async gitAll(what: GitAction): Promise<void> {
    const { projectId, gitBusy } = this.state;
    const root = this.project?.root;
    if (!projectId || !root || this.readOnly || gitBusy) return;
    const repos = this.reposTo(what);
    if (repos.length === 0) return;
    this.store.set({ gitBusy: what, gitError: undefined });
    const failed: string[] = [];
    for (const repo of repos) {
      try {
        await this.transport.call(`vcs.${what}`, { projectId, checkout: repoFolder(root, repo) });
      } catch (e) {
        failed.push(`${visible(repo)}: ${withDetail(e, this.machine)}`);
      }
      this.repoReads.actedOn(repo);
    }
    this.store.set({ gitBusy: undefined, gitError: failed.length > 0 ? failed.join("\n") : undefined });
    const n = repos.length - failed.length;
    if (n > 0) this.say(`${what === "fetch" ? "Fetched" : what === "pull" ? "Pulled" : "Pushed"} ${plural(n, "repository", "repositories")}.`);
  }

  /** Closes a tab of the editor if it is open, without asking about unsaved text. A phone has none. */
  closeIfOpen(id: string): void {
    this.#desk?.tabs.closeIfOpen(id);
  }

  // A compare tab goes once there is nothing left to choose.
  #closeSettledCompares(): () => void {
    let before = this.buffers.store.get().all;
    return this.buffers.store.subscribe(() => {
      const was = before;
      before = this.buffers.store.get().all;
      for (const [key, b] of Object.entries(was)) {
        if (!b.disk || before[key]?.disk || b.ref.projectId !== this.state.projectId) continue;
        this.closeIfOpen(tabId({ kind: "compare", path: b.ref.path, checkout: b.ref.checkout }));
      }
    });
  }

  /* Settings */

  /** Applies a change at once, and puts the old value back if it is not saved. */
  saveSettings(patch: SettingsPatch): Promise<boolean> {
    return this.#settings.save(patch);
  }

  #quitAsked = false;

  /** Opens Settings at Updates with its Quit question asked, as the desktop app's Quit does. */
  askQuit(): void {
    this.#quitAsked = true;
    this.openSettings("updates");
  }

  /** Whether Quit was asked for and not yet shown; asking shows it once. */
  takeQuitAsk(): boolean {
    const asked = this.#quitAsked;
    this.#quitAsked = false;
    return asked;
  }

  /**
   * Opens where a device is paired: Devices, or Remote and account while
   * remote access is off, since no device can pair until it is on. When the
   * host cannot say, Devices, which says so too.
   */
  async openPairing(): Promise<void> {
    const on = await this.transport.call("remote.get", {}).then((r) => r.enabled, () => true);
    this.openSettings(on ? "devices" : "remote");
  }

  openSettings(page?: string): void {
    if (page) this.store.set({ settingsPage: page });
    this.open({ kind: "settings" });
    this.#desk?.panes.settingsOpened();
  }

  /* Git */

  /** Fetches, pulls or pushes the checkout, and says whether it did. */
  git(what: GitAction, opts?: GitOptions): Promise<boolean> {
    return this.#gitOf().then((g) => g.run(what, opts));
  }

  /** Takes a change's staged part out of the index. The file is not touched. */
  unstage(c: Change): Promise<void> {
    return this.#gitOf().then((g) => g.unstage(c));
  }

  /** Commits these changes with the message being written, or amends the last commit while Amend is on. */
  /** Commits checked, of their staged parts where some are partly staged, unless whole. */
  commit(checked: Change[], whole = false): Promise<void> {
    return this.#gitOf().then((g) => g.commit(checked, whole));
  }

  /** Turns Amend on or off for the commit being written. */
  amend(on: boolean): Promise<void> {
    return this.#gitOf().then((g) => (on ? g.startAmend() : g.stopAmend()));
  }

  /** Pulls, and pushes only if the pull worked. */
  pullThenPush(): Promise<void> {
    return this.#gitOf().then((g) => g.pullThenPush());
  }

  // Says what a call that went unanswered means for the person.
  #failed(what: string, e: unknown): void {
    const err = e as HostError;
    if (saidByDialog(err, this.state.conn)) return;
    this.#sayFailure(err, `${what}: ${errorText(err, this.machine)}`);
  }

  // Failures held while the project open last is read before the project
  // list says it is still there.
  #held: { err: HostError; text: string }[] | undefined;

  #sayFailure(err: HostError, text: string): void {
    if (this.#held) this.#held.push({ err, text });
    else this.say(text);
  }

  // Says the failures held; what was not found is left out when the project
  // was not there to find it in.
  #sayHeld(there: boolean): void {
    const held = this.#held ?? [];
    this.#held = undefined;
    for (const { err, text } of held) if (there || err.code !== "not_found") this.say(text);
  }

  /** Runs an action and says why it failed. Returns whether it succeeded. */
  async attempt(action: () => Promise<unknown>): Promise<boolean> {
    try {
      await action();
      return true;
    } catch (e) {
      const err = e as HostError;
      if (saidByDialog(err, this.state.conn)) return false;
      this.#sayFailure(err, errorText(err, this.machine));
      return false;
    }
  }

  /* Layout */

  setLayout(layout: Layout): void {
    this.desk.tabs.set(layout);
  }

  /**
   * A git view of the project folder, moved to the repository it is about
   * when the folder holds several: a file's to the one that holds it, and
   * the rest to the one picked. A file in no repository's stays.
   */
  gitTab(tab: Tab): Tab {
    if (!("checkout" in tab) || tab.checkout !== "" || !severalRepos(this.state.repos) || (tab.kind === "compareRef" && tab.topAt)) return tab;
    switch (tab.kind) {
      case "diff":
      case "compareRef":
      case "fileAt":
      case "lineHistory":
      case "conflict":
        return { ...tab, ...this.gitFile("", tab.path) };
      case "gitLog": {
        if (!tab.path) return { ...tab, checkout: this.gitCheckout() };
        const f = this.gitFile("", tab.path);
        if (!f) return tab;
        const { path: _, folder: __, ...rest } = tab;
        return f.path ? { ...tab, ...f } : { ...rest, checkout: f.checkout };
      }
      case "commit":
      case "stashes":
      case "compareTree":
      case "compareCommits":
      case "compareBranches":
      case "review":
      case "merge":
        return { ...tab, checkout: this.gitCheckout() };
      default:
        return tab;
    }
  }

  open(tab: Tab): void {
    // Its pane, wherever it is, shows the search it was opened with.
    if (tab.kind === "replace") this.store.set({ replaceSearch: tab });
    // Settings, Worktrees, Run configurations and Replace in files moved out of the editor open where they are.
    if (this.#desk && !this.#desk.panes.opensInEditor(tab)) return;
    tab = this.gitTab(tab);
    if (tab.kind === "file") {
      // A file of a repository's own folder is the file of the project folder that Files shows.
      tab = { ...tab, ...projectFile(this.state.repos, this.project?.root ?? "", tab.checkout, tab.path) };
      if (tab.checkout === "") this.#followRepo(tab.path);
      this.#desk?.opening(tab);
    }
    // A phone has no tabs: a file shows on its file screen, and the rest of
    // what it opens it shows itself.
    if (!this.#desk) return void (tab.kind === "file" && this.onOpenFile?.(tab));
    this.#desk.tabs.open(tab);
    this.#desk.panes.opened();
  }

  /**
   * The project claude.status was asked about, or is being asked about,
   * since the last sign-in ("" for none), or undefined to ask again.
   */
  #claudeAskedFor: string | undefined;

  /**
   * Asks the host once for the open project whether Claude Code is
   * installed and signed in, a key saved for that project counting, and
   * keeps the answer until a sign-in starts or the project changes; again
   * asks anew, as Check again does. claude answers from its stored sign-in,
   * without the network. Not for a Watch device, which cannot install or
   * sign in.
   */
  async checkClaude(again = false): Promise<ClaudeStatus | undefined> {
    const project = this.state.projectId ?? "";
    if ((this.#claudeAskedFor === project && !again) || this.readOnly || this.watchOnly) return this.state.claude;
    // The last project's answer is not said of this one while it is asked.
    if (this.#claudeAskedFor !== project) this.store.set({ claude: undefined });
    this.#claudeAskedFor = project;
    try {
      const r = await this.transport.call("claude.status", project ? { projectId: project } : {});
      // An answer about a project left since is not this one's.
      if (this.#claudeAskedFor === project) this.store.set({ claude: r });
      return r;
    } catch {
      // Unknown, so nothing is said to block; asked again on the next screen.
      if (this.#claudeAskedFor === project) this.#claudeAskedFor = undefined;
      return undefined;
    }
  }

  /** The CLI's own sign-in in a terminal, and the steps. */
  async signIn(): Promise<void> {
    this.#claudeAskedFor = undefined;
    this.store.set({ claude: undefined });
    this.open({ kind: "signinHelp" });
    this.open({ kind: "signin" });
    if (this.state.signinTerm || this.readOnly) return;
    await this.attempt(async () => {
      const t = await this.transport.call("term.open", { projectId: "", checkout: "", ...termSize });
      this.store.set({ signinTerm: t.id });
      await this.transport.call("term.input", { id: t.id, data: signInCommand + "\r" });
    });
  }

  /** Where the caret is in the file tab on screen. */
  /** The caret's place, in the file on screen. */
  here(): Place | undefined {
    const tab = this.activeTab();
    if (tab?.kind !== "file") return undefined;
    const at = this.state.cursor ?? { line: tab.line ?? 1, col: tab.col ?? 1 };
    return { checkout: tab.checkout, path: tab.path, line: at.line, col: at.col };
  }

  openFile(path: string, line?: number, col?: number): void {
    this.open({ kind: "file", path, checkout: this.state.checkout, line, col });
  }

  /** A file tab's cursor is at the place it was opened at. */
  landed(tab: Tab): void {
    this.#desk?.tabs.landed(tab);
  }

  /** Opens a session from a notice: the phone's way when it is on screen, else the desk's. */
  showSession(sessionId: string): void {
    if (this.onNotificationClick) this.onNotificationClick(sessionId);
    else this.openSession(sessionId);
  }

  openSession(sessionId: string): void {
    const s = this.state.sessions?.find((x) => x.id === sessionId);
    if (s && this.state.projects && !this.state.projects.some((p) => p.id === s.projectId)) {
      void this.#offerReopen(s);
      return;
    }
    const tab: Tab = { kind: "session", sessionId };
    if (s && s.projectId !== this.state.projectId) this.switchProject(s.projectId, () => this.open(tab));
    else this.open(tab);
    this.store.set((st) => (st.toast?.sessionId === sessionId ? { toast: undefined } : {}));
  }

  // A session of a closed project is reached by opening its folder again. The
  // host remembers the folders of closed projects; one it has forgotten, or a
  // device that may only watch, is told what to do instead.
  async #offerReopen(s: Session): Promise<void> {
    this.store.set((st) => (st.toast?.sessionId === s.id ? { toast: undefined } : {}));
    const known = this.readOnly
      ? undefined
      : await this.transport.call("projects.closed", {}).then(
          (r) => r.projects.find((p) => p.id === s.projectId),
          () => undefined,
        );
    if (!known) return this.say(`Open the project folder again to reach ${s.name}.`);
    this.store.set({
      dialog: {
        kind: "confirm",
        title: `Reopen ${known.name}?`,
        text: `${s.name} runs in a project that was closed. Opening its folder again brings its sessions back.`,
        facts: [["Folder", known.root]],
        action: "Reopen folder",
        busy: "Opening...",
        run: async () => {
          const error = await this.openProject(known.root);
          if (error) throw new Error(error);
          this.openSession(s.id);
        },
      },
    });
  }

  /* Tabs, the desk's: a phone has none. */

  focus(group: number, index?: number): void {
    this.desk.tabs.focus(group, index);
  }

  split(id: string): void {
    this.desk.tabs.split(id);
  }

  /** Split right on the tab on screen, or says why it cannot. */
  splitFocused(): void {
    this.desk.tabs.splitFocused();
  }

  fileRef(tab: { path: string; checkout: string }): FileRef {
    return { projectId: this.state.projectId!, checkout: tab.checkout, path: tab.path };
  }

  /** Closes a tab, asking first if it holds unsaved text. A session keeps running. */
  close(id: string): void {
    this.closeTabs([id]);
  }

  /** Closes tabs, asking once about those that hold unsaved text and closing the rest at once. */
  closeTabs(ids: readonly string[]): void {
    this.#desk?.tabs.close(ids);
  }

  /** Whether a tab holds text not yet saved. */
  unsaved(tab: Tab): boolean {
    return this.#desk?.tabs.unsaved(tab) ?? false;
  }

  /** Shows a file in Files, its folders opened and its row selected, in the checkout it is of. */
  selectInFiles(file: { path: string; checkout: string }): void {
    const scratch = isScratch(file.checkout);
    if (!scratch && file.checkout !== this.state.checkout) this.setCheckout(file.checkout);
    this.showPane("files");
    this.store.set({ selectInFiles: { path: file.path, n: (this.state.selectInFiles?.n ?? 0) + 1, ...(scratch ? { scratch } : {}) } });
  }

  /** Asks for a new scratch file's language and name. */
  newScratch(): void {
    this.store.set({ dialog: { kind: "newScratch" } });
  }

  /** A scratch file was made: Scratches lists it, and it opens. */
  scratchMade(path: string): void {
    this.store.set((s) => ({ treeTick: s.treeTick + 1 }));
    this.open({ kind: "file", path, checkout: ScratchCheckout });
  }

  pinTab(id: string, on: boolean): void {
    this.desk.tabs.pin(id, on);
  }

  /** Puts the tabs of a group into the group beside it, or with all, every group's into one. */
  unsplit(group: number | "all"): void {
    this.desk.tabs.unsplit(group);
  }

  /** The tabs closed last in this project, newest first, that Reopen closed tab brings back. */
  closedTabs(): readonly Tab[] {
    return this.desk.tabs.closed();
  }

  /** Opens a closed tab again, the one closed last unless told which. */
  reopenClosed(tab?: Tab): void {
    this.desk.tabs.reopenClosed(tab);
  }

  // The sign-in tab goes with its terminal, which closes with it.
  #tabClosed(tab: Tab): void {
    const signinTerm = tab.kind === "signin" ? this.state.signinTerm : undefined;
    if (!signinTerm) return;
    this.store.set({ signinTerm: undefined });
    this.#dropTerminal(signinTerm);
    void this.attempt(() => this.transport.call("term.close", { id: signinTerm }));
  }

  activeTab(): Tab | undefined {
    return activeTab(this.state.layout.groups[this.state.layout.focused]!);
  }

  activeTabId(): string | undefined {
    const t = this.activeTab();
    return t && tabId(t);
  }

  /** The sessions whose terminals are on screen. */
  visibleSessions(): string[] {
    if (this.showing) return this.showing();
    const l = this.state.layout;
    const shown = isSmall(this.state.width) ? [l.groups[l.focused]!] : l.groups;
    return shown.map(activeTab).flatMap((t) => (t?.kind === "session" ? [t.sessionId] : []));
  }

  switchProject(id: string, then?: () => void): void {
    if (id === this.state.projectId) return then?.();
    const go = () => {
      this.#leaveFor(id);
      then?.();
    };
    const keys = this.#unsavedKeys();
    if (keys.length > 0) this.store.set({ dialog: { kind: "unsaved", keys, then: go } });
    else go();
  }

  // The open project's files are let go, saved or not.
  #leaveFor(id: string | undefined): void {
    for (const key of Object.keys(this.buffers.store.get().all)) this.buffers.forget(key);
    void this.#enter(id);
  }

  #unsavedKeys(): string[] {
    return this.buffers.dirty().map((b) => fileKey(b.ref));
  }

  /** Opens the project and folder a session works in, then does then. */
  toSessionFolder(s: Pick<Session, "projectId" | "checkout">, then: () => void): void {
    this.switchProject(s.projectId, () => {
      // A session in a repository's own folder works in the project folder that holds it.
      const { repos } = this.state;
      const r = severalRepos(repos) ? repoAtFolder(repos, this.project?.root ?? "", s.checkout) : undefined;
      if (r) {
        if (this.state.checkout !== "") this.setCheckout("");
        this.setRepo(r.path);
      } else this.setCheckout(s.checkout);
      then();
    });
  }

  setCheckout(checkout: string): void {
    this.store.set({ checkout, status: undefined, ...noCommit(), commitMessage: commitDraft(this.storage, this.#draftPlace({ ...this.state, checkout })), treeTick: this.state.treeTick + 1 });
    void this.#watchProject();
  }

  /**
   * A file or folder of a checkout was deleted, or renamed to `to`. Its tabs
   * close; a renamed file's editor opens again at the new name. Unsaved text
   * is the caller's to ask about first.
   */
  // Paths changed lately, with when, and when each open file was first seen
  // deleted: a rename may come as a delete and a create in two changes.
  #recent: { projectId: string; checkout: string; path: string; at: number }[] = [];
  readonly #goneAt = new Map<string, number>();

  /**
   * Follows files renamed on disk: an open file deleted lately whose text a
   * path changed lately now has. With nothing unsaved its tab goes there; with
   * unsaved edits its notice says where it went, to follow from there.
   */
  async #followRenames(projectId: string, checkout: string, paths: string[]): Promise<void> {
    const now = Date.now();
    this.#recent = [...this.#recent.filter((r) => now - r.at <= renameWindow), ...paths.map((path) => ({ projectId, checkout, path, at: now }))];
    const candidates = [...new Set(this.#recent.filter((r) => r.projectId === projectId && r.checkout === checkout).map((r) => r.path))];
    for (const b of Object.values(this.buffers.store.get().all)) {
      const key = fileKey(b.ref);
      if (!b.disk || b.disk.text !== undefined || b.disk.why || b.disk.movedTo) {
        if (!b.disk) this.#goneAt.delete(key);
        continue;
      }
      if (b.ref.projectId !== projectId || b.ref.checkout !== checkout) continue;
      const gone = this.#goneAt.get(key) ?? now;
      this.#goneAt.set(key, gone);
      if (now - gone > renameWindow) continue;
      const to = await this.buffers.renamedTo(key, candidates);
      if (to === undefined || this.state.projectId !== projectId) continue;
      this.#goneAt.delete(key);
      if (isDirty(this.buffers.get(key)!)) this.buffers.movedOnDisk(key, to);
      else this.pathMoved(checkout, b.ref.path, to);
    }
  }

  /** Takes a file's tab, with its unsaved edits, to where it was renamed on disk. */
  async followMove(key: string): Promise<void> {
    const b = this.buffers.get(key);
    const to = b?.disk?.movedTo;
    if (!b || to === undefined) return;
    const mine = b.text;
    this.pathMoved(b.ref.checkout, b.ref.path, to);
    const ref = { ...b.ref, path: to };
    await this.buffers.open(ref);
    this.buffers.replace(fileKey(ref), mine);
  }

  pathMoved(checkout: string, path: string, to?: string): void {
    this.#desk?.tabs.pathMoved(checkout, path, to);
    // Files read for edits that no tab shows, such as a move's import edits.
    for (const b of Object.values(this.buffers.store.get().all)) {
      if (b.ref.projectId === this.state.projectId && b.ref.checkout === checkout && within(b.ref.path, path)) this.buffers.forget(fileKey(b.ref));
    }
  }

  /**
   * Opens a closed project's folder again (from projects.closed). The host
   * gives it back its id, which brings its sessions back under it.
   */
  async reopenProject(project: { root: string }): Promise<void> {
    const error = await this.openProject(project.root);
    if (error) this.say(`${project.root}: ${error}`);
  }

  /** A worktree's folder was removed: nothing stays open on it. */
  checkoutRemoved(path: string, projectId = this.state.projectId ?? ""): void {
    // Review's marks load with Review; a phone may never open it.
    void import("../review/viewed.ts").then(({ forgetViewed }) => forgetViewed(this.storage, projectId, path));
    this.#desk?.tabs.checkoutRemoved(path);
    if (this.state.checkout === path) this.setCheckout("");
    if (this.state.reviewCheckout === path) this.store.set({ reviewCheckout: "" });
  }

  /** Opens a folder. Returns the error to show under the field, if any. */
  async openProject(path: string): Promise<string | undefined> {
    try {
      const project = await this.transport.call("projects.open", { path: path.trim() });
      const { projects } = await this.transport.call("projects.list", {});
      this.store.set({ projects });
      this.switchProject(project.id);
      return undefined;
    } catch (e) {
      return errorText(e, this.machine);
    }
  }

  async renameProject(id: string, name: string): Promise<void> {
    // Renamed once the host says so: the list read after it is for order
    // alone, and if it fails the next change reads it again.
    this.replaceProject(await this.transport.call("projects.rename", { id, name }));
    await this.transport.call("projects.list", {}).then(({ projects }) => this.store.set({ projects }), () => undefined);
  }

  async closeProject(id: string): Promise<void> {
    await this.attempt(async () => {
      const listed = (this.state.sessions ?? []).filter((s) => s.projectId === id);
      const sessions = listed.filter((s) => s.termId && s.state !== "exited");
      const { terminals } = await this.transport.call("term.list", { projectId: id });
      const closing = this.state.projects?.find((p) => p.id === id);
      const remove = async () => {
        await this.transport.call("projects.close", { id });
        const { projects } = await this.transport.call("projects.list", {});
        this.store.set({ projects });
        if (this.state.projectId === id) this.#leaveFor(projects[0]?.id);
        // Its folder opens again with the same id, which brings back its sessions.
        if (closing) this.say(`Closed ${closing.name}.`, { label: "Undo", run: () => void this.reopenProject(closing) });
      };
      const end = async () => {
        // Stopped sessions are ended too, or they stay listed under Other
        // folders as if running.
        for (const s of listed) await this.transport.call("sessions.end", { id: s.id });
        for (const t of terminals) {
          await this.transport.call("term.close", { id: t.id });
          this.#dropTerminal(t.id);
        }
        await remove();
        await this.loadSessions();
      };
      // Unsaved files are asked about first, and nothing is ended before that.
      const unsaved = async (then: () => Promise<void>) => {
        const keys = this.state.projectId === id ? this.#unsavedKeys() : [];
        if (keys.length === 0) return then();
        this.store.set({ dialog: { kind: "unsaved", keys, then: () => void this.attempt(then) } });
      };
      if (sessions.length + terminals.length === 0) return unsaved(remove);
      const count = (n: number, one: string) => (n ? plural(n, one) : "");
      const what = [count(sessions.length, "Claude session"), count(terminals.length, "shell")].filter(Boolean).join(" and ");
      const name = this.state.projects?.find((p) => p.id === id)?.name ?? "the project";
      this.store.set({
        dialog: {
          kind: "confirm",
          title: `Close ${name}?`,
          text: `Still running: ${what}. If you keep them running, they are there when you reopen the folder.`,
          action: "Close, keep running",
          busy: "Closing...",
          run: () => unsaved(remove),
          other: { action: "End them and close", run: () => unsaved(end) },
        },
      });
    });
  }

  /* Tool window, dock and overlays */

  /** A notice from the app itself. */
  say(text: string, action?: Toast["action"]): void {
    this.store.set({ toast: { title: "Flockdeck", text, ...(action && { action }) } });
  }

  /** Closes this dialog, and not one that has since taken its place. */
  closeDialog(dialog: State["dialog"]): void {
    if (this.state.dialog === dialog) this.store.set({ dialog: undefined });
  }

  /** Opens the team tab with task in its field, as typed for a new session. */
  startTeamWith(task: string): void {
    if (task.trim()) this.store.set({ teamTask: task });
    this.open({ kind: "team" });
  }

  /** The team tab with a helper picked, its answers and the way to its branch beside it. */
  showTeamNode(id: string): void {
    this.store.set({ teamPick: id });
    this.open({ kind: "team" });
  }

  /** The team outline beside the team's graph and roles. */
  showTeam(): void {
    this.showTool("team", false);
    this.open({ kind: "team" });
  }

  /** Checks in the tool window, the branch's diff, and the merge beside it. */
  /** The review of checkout: its diff, focused at file if given, with Confirm merge beside it and the Review tool window. */
  showReview(checkout: string, file?: string): void {
    this.store.set({ reviewCheckout: checkout, focusReview: checkout, focusReviewFile: file });
    this.#desk?.tabs.openReview(checkout, (tab) => this.open(tab));
    // The tool window first: one moved into the editor is a tab, which would
    // otherwise be the one in front.
    this.showTool("review", false);
    this.open({ kind: "review", checkout });
  }

  showTool(tool: Tool, toggle = true): void {
    if (toggle) this.togglePane(tool);
    else this.showPane(tool);
  }

  resize(px: number | Viewport): void {
    const width = widthClass(px);
    if (width === this.state.width) return;
    this.store.set({ width });
    if (isSmall(width)) this.#desk?.panes.narrowed();
  }

  /* Panes, the desk's: a phone has none. */

  /** Whether a pane is in sight: showing in its area or floating, or a tab of the editor. */
  paneShown(p: PaneId): boolean {
    return this.#desk?.panes.shown(p) ?? false;
  }

  /** Shows a pane where it lives: in its dock area, floating, or as a tab of the editor. */
  showPane(p: PaneId): void {
    this.#desk?.panes.show(p);
  }

  hidePane(p: PaneId): void {
    this.#desk?.panes.hide(p);
  }

  togglePane(p: PaneId): void {
    this.#desk?.panes.toggle(p);
  }

  /** Hides the panes of a dock area. */
  hideArea(area: Area): void {
    this.desk.panes.hideArea(area);
  }

  /** Moves a pane to a place and shows it there. Into the editor it becomes a tab; out of it, its tab closes. */
  movePane(p: PaneId, place: PanePlace): void {
    this.desk.panes.move(p, place);
  }

  /** Puts every pane back where it started, with Files showing, and closes the tabs of panes moved into the editor. */
  resetLayout(): void {
    this.desk.panes.reset();
  }

  setPaneSize(area: Area, px: number | undefined): void {
    this.desk.panes.setSize(area, px);
  }

  setPaneRatio(area: Area, share: number): void {
    this.desk.panes.setRatio(area, share);
  }

  setPaneFloat(p: PaneId, r: Rect): void {
    this.desk.panes.setFloat(p, r);
  }

  /** Shows view: a view of the Problems pane, or the terminal, Debug or Tests. */
  showDock(view: DockView): void {
    if (view === "terminal" || view === "debug" || view === "tests") return this.showPane(view);
    this.store.set({ dockView: view });
    this.showPane("results");
  }

  /** Shows view, or hides it when it shows already. */
  toggleDockView(view: DockView): void {
    const pane = view === "terminal" || view === "debug" || view === "tests" ? view : "results";
    if (this.paneShown(pane) && (pane !== "results" || this.state.dockView === view)) this.hidePane(pane);
    else this.showDock(view);
  }

  /** Shows or hides the terminal, with a shell in it. */
  async toggleDock(): Promise<void> {
    const open = !this.paneShown("terminal");
    this.togglePane("terminal");
    if (open && this.state.dockTerms.length === 0) await this.openShell();
  }

  /** Opens a shell in the dock and returns its id, or nothing if it did not open. */
  openShell(): Promise<string | undefined> {
    return this.desk.shells.open();
  }

  /** Asks for a shell's new name, and gives it. */
  askRenameShell(id: string): void {
    const t = this.state.dockTerms.find((x) => x.id === id);
    if (!t || this.readOnly) return;
    this.store.set({ dialog: { kind: "rename", title: `Rename ${t.title}`, value: t.title, run: (name) => this.desk.shells.rename(id, name) } });
  }

  closeShell(id: string): Promise<void> {
    return this.desk.shells.close(id);
  }

  nextWaiting(step: 1 | -1): void {
    const tab = this.activeTab();
    // One of a closed project comes once none of the open ones waits: opening
    // it offers to reopen its folder. Gone through with the others, it would
    // be the next one every time, as its tab never opens.
    const next = nextWaiting(this.reachableWaiting(), tab?.kind === "session" ? tab.sessionId : undefined, step) ?? waiting(this.state.sessions ?? [])[0];
    // A key or button that seems to do nothing says why.
    if (next) this.openSession(next.id);
    else this.say("No session is waiting.");
  }

  /**
   * The waiting sessions Next waiting goes through. A session of a closed
   * project cannot be opened here, and openSession only says so. Counted, it
   * would be the next one every time and the others would never be reached.
   */
  reachableWaiting(): Session[] {
    const { projects } = this.state;
    return waiting((this.state.sessions ?? []).filter((s) => !projects || projects.some((p) => p.id === s.projectId)));
  }

  /** Opens the next or previous session of the open projects, in the Sessions list's order. */
  nextSession(step: 1 | -1): void {
    const tab = this.activeTab();
    const next = nextSession(this.state.sessions ?? [], this.state.projects ?? [], tab?.kind === "session" ? tab.sessionId : undefined, step, readGrouping(this.storage));
    if (next) this.openSession(next.id);
    else this.say("No session is open.");
  }
}
