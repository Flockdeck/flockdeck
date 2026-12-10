// Window state and the actions that change it.
import type { Change, PendingRequest, Project, Session, Settings, SettingsPatch, StatusResult, Terminal, Usage } from "../../../proto/ts/proto.ts";
import { browserNotifier, readSettings, writeSettings, type Notifier, type NotifySettings } from "../notify/notify.ts";
import type { Answered } from "../phone/cards/model.ts";
import { HostError, type ConnectionState, type Transport } from "../net/transport.ts";
import { defaults, importedProjectsText } from "../settings/model.ts";
import { Buffers, fileKey, isDirty, type FileRef } from "../files/buffers.ts";
import { Lsp } from "../editor/lsp/model.ts";
import { nextWaiting, termSize } from "../sessions/model.ts";
import { createStore, type Store } from "./store.ts";
import { followFavicon } from "./favicon.ts";
import { activeTab, clamp, closeTab, emptyLayout, find, focusTab, groupsAllowed, landTab, openTab, parseLayout, splitRight, tabId, widthClass, type Layout, type Tab, type Width, isSmall } from "./layout.ts";
import { plural, withDetail } from "./text.ts";
import { within } from "../files/ops.ts";
import type { Storage } from "./storage.ts";

export type Tool = "files" | "sessions" | "needs" | "changes" | "team" | "review";

export interface Toast {
  title: string;
  text: string;
  sessionId?: string;
  /** A notice about a session's state, which goes once the state does. */
  waiting?: boolean;
}

export type DialogSpec =
  // Under the text: a block of code, then a line, or a table of facts.
  | { kind: "confirm"; title: string; text: string; code?: string; note?: string; facts?: [string, string][]; action: string; busy: string; danger?: boolean; run: () => Promise<void>; other?: { action: string; run: () => Promise<void> } }
  | { kind: "rename"; title: string; value: string; run: (name: string) => Promise<void> }
  | { kind: "unsaved"; keys: string[]; then: () => void }
  | { kind: "help" };

export interface Cursor {
  line: number;
  col: number;
}

export interface State {
  conn: ConnectionState;
  /** Whether a connection was ever made, so a drop is told from a start. */
  everConnected: boolean;
  projects: Project[] | undefined;
  projectId: string | undefined;
  /** The working tree Files and Changes show. Empty means the project root. */
  checkout: string;
  sessions: Session[] | undefined;
  status: StatusResult | "nogit" | undefined;
  /** Why the last read of the status failed. */
  statusError: string | undefined;
  layout: Layout;
  width: Width;
  tool: Tool | undefined;
  /** The checkout the Review tool window is about. */
  reviewCheckout: string;
  toolWidth: number | undefined;
  dockOpen: boolean;
  /** What the dock shows. */
  dockView: "terminal" | "usages" | "problems";
  dockHeight: number;
  dockTerms: Terminal[];
  /** The terminal of the Sign in to Claude tab. */
  signinTerm: string | undefined;
  dockActive: string | undefined;
  command: { chip: string; find?: boolean } | undefined;
  dialog: DialogSpec | undefined;
  toast: Toast | undefined;
  /** The notice about the previous version of the app is due. */
  cutover: boolean;
  /** What Claude is waiting on, and what was recently. */
  requests: PendingRequest[];
  /** What this window answered, by request id. */
  answers: Record<string, Answered>;
  notify: NotifySettings;
  cursor: Cursor | undefined;
  /** Undefined from a host without usage. */
  usage: Usage | undefined;
  /** The host's settings; the defaults until it has said. */
  settings: Settings;
  /** The section the settings tab shows. */
  settingsPage: string;
  /** A shortcut is being recorded, so keys are not actions. */
  recording: boolean;
  /** Rises when folders may have changed on disk. */
  treeTick: number;
  pushRejected: string | undefined;
  /** The commit being written. It belongs to one checkout of one project. */
  commitMessage: string;
  unchecked: ReadonlySet<string>;
  gitBusy: GitAction | "commit" | undefined;
  gitError: string | undefined;
  /** Why the host is not on the relay; undefined while it is. */
  relayDown: "unreachable" | "refused" | undefined;
  /** This window quit the host. Cleared when a host answers again. */
  quit: boolean;
}

type GitAction = "fetch" | "pull" | "push";

const noCommit = () => ({ commitMessage: "", unchecked: new Set<string>(), statusError: undefined, gitError: undefined, pushRejected: undefined });

export const memoryStorage = (): Storage => {
  const m = new Map<string, string>();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => void m.set(k, v) };
};

/** The CLI does the signing in; Flockdeck never sees the password. */
export const signInCommand = "claude auth login";

// Changes that arrive together are read once.
const statusDelay = 250;

const layoutKey = (id: string) => "flockdeck.layout." + id;

/** How many answered requests of one session are kept, newest first. */
export const settledKept = 20;

/**
 * The requests worth keeping: every open one, and the newest answered ones of
 * each session. Without this the list grows for as long as the window is open.
 */
export function keepRequests(list: PendingRequest[]): PendingRequest[] {
  const count = new Map<string, number>();
  const keep = new Set<PendingRequest>();
  for (const r of [...list].sort((a, b) => b.openedAt.localeCompare(a.openedAt))) {
    if (r.outcome === "open") {
      keep.add(r);
      continue;
    }
    const n = count.get(r.sessionId) ?? 0;
    if (n < settledKept) keep.add(r);
    count.set(r.sessionId, n + 1);
  }
  return list.filter((r) => keep.has(r));
}

export class Controller {
  readonly store: Store<State>;
  readonly buffers: Buffers;
  readonly lsp: Lsp;
  readonly transport: Transport;
  /** The browser's notifications. Tests put their own here. */
  notifier: Notifier = browserNotifier();
  /** Set by the phone companion, which shows a session its own way. */
  onNotificationClick: ((sessionId: string) => void) | undefined;
  /** Set by the phone companion: the sessions its screen shows, in place of
   * the desk's tabs, which it does not draw. */
  showing: (() => string[]) | undefined;
  #storage: Storage;
  #offs: (() => void)[] = [];
  #statusTimer: ReturnType<typeof setTimeout> | undefined;
  #termGone = new Set<(id?: string) => void>();
  /** The host's settings have been read, so a change to them can be saved. */
  #settingsRead = false;

  constructor(transport: Transport, storage: Storage = memoryStorage(), px = 1440) {
    this.transport = transport;
    this.#storage = storage;
    this.buffers = new Buffers(transport);
    this.lsp = new Lsp(transport, this.buffers, () => !this.readOnly);
    const width = widthClass(px);
    const sizes = this.#json<{ toolWidth?: number; dockHeight?: number; dockOpen?: boolean }>("flockdeck.sizes") ?? {};
    this.store = createStore<State>({
      conn: transport.state, everConnected: false, projects: undefined, projectId: undefined, checkout: "",
      sessions: undefined, status: undefined, layout: emptyLayout(), width,
      tool: isSmall(width) ? undefined : "files",
      reviewCheckout: "", toolWidth: sizes.toolWidth, dockHeight: sizes.dockHeight ?? 160,
      dockOpen: isSmall(width) ? false : (sizes.dockOpen ?? false),
      dockView: "terminal", dockTerms: [], dockActive: undefined, signinTerm: undefined, command: undefined, dialog: undefined, toast: undefined, cutover: false,
      requests: [], answers: {}, notify: readSettings(storage),
      cursor: undefined, usage: undefined, treeTick: 0, settings: defaults, settingsPage: "general", recording: false, gitBusy: undefined, relayDown: undefined, quit: false, ...noCommit(),
    });
    this.#offs.push(
      transport.watchState((conn) => this.#connection(conn)),
      transport.on("host.notice", (n) => {
        if (n.kind === "offline") this.store.set({ relayDown: n.message === "" ? undefined : n.message === "refused" ? "refused" : "unreachable" });
        else if (n.kind === "updateReady") this.say(n.message);
      }),
      transport.on("settings.changed", (s) => this.#hostSettings(s)),
      transport.on("session.changed", (s) => this.#session(s)),
      transport.on("usage.changed", (usage) => this.store.set({ usage })),
      transport.on("request.opened", (r) => this.#request(r)),
      transport.on("request.changed", (r) => this.#request(r)),
      transport.on("session.exited", (e) => void this.#exited(e.id)),
      transport.on("files.changed", (e) => {
        if (e.projectId !== this.state.projectId) return;
        for (const path of e.paths) {
          void this.buffers.changedOnDisk(fileKey({ projectId: e.projectId, checkout: e.checkout ?? "", path }));
        }
        this.store.set((s) => ({ treeTick: s.treeTick + 1 }));
        this.refreshStatusSoon();
      }),
      transport.on("vcs.changed", (e) => e.projectId === this.state.projectId && this.refreshStatusSoon()),
    );
    this.#offs.push(this.#closeSettledCompares(), followFavicon(this.store));
    if (transport.state.status === "connected") this.#connection(transport.state);
  }

  dispose(): void {
    clearTimeout(this.#statusTimer);
    this.lsp.dispose();
    this.#offs.forEach((off) => off());
    this.#termGone.forEach((l) => l());
  }

  /** Called with a terminal's id once it is closed, and with none when the window is. */
  onTerminalGone(listener: (id?: string) => void): void {
    this.#termGone.add(listener);
  }

  #dropTerminal(id: string | undefined): void {
    if (id) this.#termGone.forEach((l) => l(id));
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
    if (this.watchOnly) return "This device can only watch";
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

  get project(): Project | undefined {
    return this.state.projects?.find((p) => p.id === this.state.projectId);
  }

  #json<T>(key: string): T | undefined {
    try {
      return JSON.parse(this.#storage.getItem(key) ?? "") as T;
    } catch {
      return undefined;
    }
  }

  #connection(conn: ConnectionState): void {
    this.store.set({ conn });
    if (conn.status !== "connected") return;
    this.#machine = conn.hello.machine;
    // The host says again if it is still offline.
    this.store.set({ everConnected: true, relayDown: undefined, quit: false });
    // Events are not replayed, so everything is read again.
    void this.reload();
  }

  async dismissCutover(): Promise<void> {
    await this.attempt(async () => {
      await this.transport.call("projects.dismissCutover", {});
      this.store.set({ cutover: false });
    });
  }

  async reload(): Promise<void> {
    await this.attempt(async () => {
      const { projects, imported, cutover } = await this.transport.call("projects.list", {});
      this.store.set({ cutover: cutover === true });
      if (imported) this.say(importedProjectsText(imported));
      const wanted = this.state.projectId ?? this.#storage.getItem("flockdeck.project") ?? undefined;
      const id = projects.some((p) => p.id === wanted) ? wanted : projects[0]?.id;
      this.store.set({ projects });
      // A session ended while this window was away sent its event to no one.
      const before = this.state.sessions ?? [];
      await this.loadSessions();
      const now = this.state.sessions;
      if (now) for (const s of before) if (!now.some((x) => x.id === s.id)) this.#gone(s.id, s.termId);
      await this.#checkSignIn();
      await this.transport.call("usage.get", {}).then(
        (usage) => this.store.set({ usage }),
        () => this.store.set({ usage: undefined }),
      );
      // Only an owner may read them; a watcher keeps the defaults.
      if (!this.watchOnly) await this.#readSettings();
      await this.transport.call("requests.list", {}).then(
        (r) => this.store.set({ requests: r.requests ?? [] }),
        (e) => {
          this.store.set({ requests: [] });
          this.#failed("Waiting permission requests could not be listed", e);
        },
      );
      if (id !== this.state.projectId) this.#enter(id);
      else await this.#watchProject();
      this.store.set((s) => ({ treeTick: s.treeTick + 1 }));
      for (const key of Object.keys(this.buffers.store.get().all)) void this.buffers.changedOnDisk(key);
    });
  }

  async setStatusLine(on: boolean): Promise<void> {
    await this.attempt(async () => this.store.set({ usage: await this.transport.call("usage.setStatusLine", { on }) }));
  }

  /** Lists a session the host has just started or resumed, so it can be
   * opened before its event or a fresh list arrives. One already listed is
   * left as it is: what the host sent since is newer. */
  keepSession(s: Session): void {
    this.store.set((st) => (st.sessions?.some((x) => x.id === s.id) ? {} : { sessions: [...(st.sessions ?? []), s] }));
  }

  async loadSessions(): Promise<void> {
    await this.attempt(async () => {
      const { sessions } = await this.transport.call("sessions.list", {});
      this.store.set({ sessions });
    });
  }

  // An ended session leaves the list, and its tabs go with it. One whose
  // process stopped by itself stays listed, with its terminal.
  async #exited(id: string): Promise<void> {
    const termId = this.state.sessions?.find((s) => s.id === id)?.termId;
    await this.loadSessions();
    if (!this.state.sessions || this.state.sessions.some((s) => s.id === id)) return;
    this.#gone(id, termId);
  }

  #gone(id: string, termId: string | undefined): void {
    this.#dropTerminal(termId);
    for (const kind of ["session", "sessionInfo"] as const) this.setLayout(closeTab(this.state.layout, tabId({ kind, sessionId: id })));
  }

  #session(s: Session): void {
    const old = this.state.sessions?.find((x) => x.id === s.id);
    this.store.set((state) => ({
      sessions: old ? state.sessions!.map((x) => (x.id === s.id ? s : x)) : [...(state.sessions ?? []), s],
    }));
    // A restarted session has a new terminal.
    if (old && old.termId !== s.termId) this.#dropTerminal(old.termId);
    // A notice that it is waiting is wrong once it has been answered.
    if (s.state !== "waiting") this.store.set((st) => (st.toast?.sessionId === s.id && st.toast.waiting ? { toast: undefined } : {}));
    const { notify } = this.state;
    const waiting = s.state === "waiting" && old?.state !== "waiting";
    // A turn that ended by itself, only if asked for: most turns end so.
    const finished = notify.finished && old?.state === "working" && (s.state === "idle" || s.state === "finished");
    if (waiting || finished) {
      const visible = this.visibleSessions().includes(s.id);
      const text = waiting ? `${s.name} is waiting${s.waitingFor === "spawn" ? " to start a helper" : s.tool ? `: ${s.tool}` : ""}` : `${s.name} has finished`;
      if (notify.inApp && !visible) this.store.set({ toast: { title: "Flockdeck", text, sessionId: s.id, waiting } });
      const away = !visible || globalThis.document?.visibilityState === "hidden";
      if (notify.browser && away) this.notifier.show(() => (this.onNotificationClick ?? ((id: string) => this.openSession(id)))(s.id));
    }
    this.refreshStatusSoon();
  }

  #request(r: PendingRequest): void {
    this.store.set((s) => {
      const requests = keepRequests(s.requests.some((x) => x.id === r.id) ? s.requests.map((x) => (x.id === r.id ? r : x)) : [...s.requests, r]);
      const answers = Object.fromEntries(Object.entries(s.answers).filter(([id]) => requests.some((x) => x.id === id)));
      return { requests, answers };
    });
  }

  /** Sends a device's decision. What came of it arrives with the request. */
  async answer(id: string, mine: Answered, extra: { reason?: string; choice?: string } = {}): Promise<void> {
    const r = await this.transport.call("requests.answer", { id, decision: mine.decision, ...extra });
    // Kept only once the host took it.
    this.store.set((s) => ({ answers: { ...s.answers, [id]: mine } }));
    // The change may have arrived first, and may have moved on from this reply.
    const held = this.state.requests.find((x) => x.id === id);
    if (!held || held.outcome === "open") this.#request(r);
  }

  setNotify(patch: Partial<NotifySettings>): void {
    const notify = { ...this.state.notify, ...patch };
    writeSettings(this.#storage, notify);
    this.store.set(notify.inApp ? { notify } : { notify, toast: undefined });
  }

  #enter(id: string | undefined): void {
    const layout = id ? parseLayout(this.#storage.getItem(layoutKey(id))) : emptyLayout();
    // The checkout Review shows is a folder of the project that was open.
    this.store.set({ projectId: id, checkout: "", reviewCheckout: "", layout, status: undefined, ...noCommit(), dockTerms: [], dockActive: undefined });
    if (id) this.#storage.setItem("flockdeck.project", id);
    void this.#watchProject();
  }

  // A host that restarted has no sign-in terminal. Kept, the sign-in tab
  // showed one that could not attach, and Start sign-in was never offered.
  // Terminals that could not be listed leave the tab as it is, and the
  // reload goes on.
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

  // The shells live in the host, so a reloaded page finds them again.
  async #loadShells(projectId: string): Promise<void> {
    // "" is the shells opened with no project.
    await this.attempt(async () => {
      const listed = await this.transport.call("term.list", { projectId });
      if ((this.state.projectId ?? "") !== projectId) return;
      // The sign-in terminal is opened with no project too; it has its own tab.
      const terminals = listed.terminals.filter((t) => t.id !== this.state.signinTerm);
      this.store.set((s) => ({
        dockTerms: terminals,
        dockActive: terminals.some((t) => t.id === s.dockActive) ? s.dockActive : terminals.at(-1)?.id,
      }));
    });
  }

  async #watchProject(): Promise<void> {
    const { projectId, checkout } = this.state;
    await this.#loadShells(projectId ?? "");
    if (!projectId) return;
    await this.lsp.load(projectId, checkout);
    if (!this.watchOnly) {
      await this.transport.call("files.watch", { projectId, checkout }).catch((e) => this.#failed("Changes on disk will not show until the page is reloaded", e));
    }
    await this.refreshStatus();
  }

  refreshStatusSoon(): void {
    clearTimeout(this.#statusTimer);
    this.#statusTimer = setTimeout(() => void this.refreshStatus(), statusDelay);
  }

  async refreshStatus(): Promise<void> {
    const { projectId, checkout } = this.state;
    if (!projectId) return;
    try {
      const status = await this.transport.call("vcs.status", { projectId, checkout });
      if (this.state.projectId === projectId && this.state.checkout === checkout) {
        const before = this.state.status;
        this.store.set({ status, statusError: undefined });
        // Git's message for a merge that has just started, so Commit is ready.
        // Only once: a message cleared by hand stays cleared.
        const began = status.merging && !(typeof before === "object" && before.merging);
        if (began && status.mergeMessage && !this.state.commitMessage.trim()) this.store.set({ commitMessage: status.mergeMessage });
        if (typeof before === "object") this.#closeStaleDiffs(checkout, before, status);
      }
    } catch (e) {
      const err = e as HostError;
      if (this.state.projectId !== projectId || this.state.checkout !== checkout) return;
      if (err.code === "unavailable" && this.state.conn.status !== "connected") return; // the dialog says so
      // A folder outside git is an answer, and only the host's words tell it from a missing project.
      if (err.code === "not_found" && /not a git/i.test(err.message)) this.store.set({ status: "nogit", statusError: undefined });
      else this.store.set({ statusError: withDetail(err) });
    }
  }

  // A diff of a change that has been committed or reverted shows nothing true.
  #closeStaleDiffs(checkout: string, before: StatusResult, now: StatusResult): void {
    const changed = new Set(now.changes.map((c) => c.path));
    for (const c of before.changes.filter((x) => !changed.has(x.path))) {
      const id = tabId({ kind: "diff", path: c.path, checkout });
      if (find(this.state.layout, id)) this.setLayout(closeTab(this.state.layout, id));
    }
  }

  // A compare tab goes once there is nothing left to choose.
  #closeSettledCompares(): () => void {
    let before = this.buffers.store.get().all;
    return this.buffers.store.subscribe(() => {
      const was = before;
      before = this.buffers.store.get().all;
      for (const [key, b] of Object.entries(was)) {
        if (!b.disk || before[key]?.disk || b.ref.projectId !== this.state.projectId) continue;
        const id = tabId({ kind: "compare", path: b.ref.path, checkout: b.ref.checkout });
        if (find(this.state.layout, id)) this.setLayout(closeTab(this.state.layout, id));
      }
    });
  }

  /* Settings */

  #settings(settings: Settings): void {
    this.store.set({ settings });
    globalThis.document?.documentElement.style.setProperty("--bl", settings.accent);
  }

  #hostSettings(settings: Settings): void {
    this.#settingsRead = true;
    this.#settings(settings);
  }

  async #readSettings(): Promise<void> {
    await this.transport.call("settings.get", {}).then(
      (s) => this.#hostSettings(s),
      (e) => this.#failed("The settings could not be read, so changes to them are not saved", e),
    );
  }

  /** Applies a change at once, and puts the old value back if it is not saved. */
  async saveSettings(patch: SettingsPatch): Promise<boolean> {
    // The change was made over the defaults on screen, not over the host's.
    if (!this.#settingsRead) {
      await this.#readSettings();
      if (this.#settingsRead) this.say("The settings have been read now. Make the change again.");
      return false;
    }
    const before = this.state.settings;
    this.#settings({ ...before, ...patch } as Settings);
    const ok = await this.attempt(async () => this.#settings(await this.transport.call("settings.set", patch)));
    if (!ok) this.#settings(before);
    return ok;
  }

  openSettings(page?: string): void {
    if (page) this.store.set({ settingsPage: page });
    this.open({ kind: "settings" });
    // Settings uses the full width, so close the default Files window.
    if (this.state.tool === "files") this.store.set({ tool: undefined });
  }

  /* Git */

  /** Fetches, pulls or pushes the checkout, and says whether it did. */
  async git(what: GitAction, confirm?: string): Promise<boolean> {
    const { projectId, checkout } = this.state;
    if (!projectId || this.state.gitBusy) return false;
    const base = { projectId, checkout };
    const here = () => this.state.projectId === projectId && this.state.checkout === checkout;
    this.store.set({ gitBusy: what, gitError: undefined });
    let done = false;
    try {
      await this.transport.call(`vcs.${what}`, what === "push" && confirm ? { ...base, confirm } : base);
      done = true;
      if (what !== "fetch" && here()) this.store.set({ pushRejected: undefined });
    } catch (e) {
      const err = e as HostError;
      const text = withDetail(err);
      if (!here()) this.say(err.message);
      else if (what === "push" && err.code === "conflict" && err.detail) {
        const risk = err.detail;
        this.store.set({
          dialog: {
            kind: "confirm",
            title: "Push anyway?",
            text: `This repository's settings change what a push sends: ${risk}.`,
            action: "Push anyway",
            busy: "Pushing...",
            danger: true,
            run: async () => {
              if (here()) await this.git("push", risk);
            },
          },
        });
      } else if (what === "push" && err.code === "git") this.store.set({ pushRejected: text });
      else this.store.set({ gitError: text });
    }
    this.store.set({ gitBusy: undefined });
    await this.refreshStatus();
    return done;
  }

  /** Takes a change's staged part out of the index. The file is not touched. */
  async unstage(c: Change): Promise<void> {
    const { projectId, checkout } = this.state;
    if (!projectId || this.readOnly) return;
    const here = () => this.state.projectId === projectId && this.state.checkout === checkout;
    this.store.set({ gitError: undefined });
    try {
      await this.transport.call("vcs.unstage", { projectId, checkout, paths: c.from ? [c.from, c.path] : [c.path] });
    } catch (e) {
      if (here()) this.store.set({ gitError: withDetail(e as HostError) });
    }
    await this.refreshStatus();
  }

  /** Commits these changes with the message being written. */
  async commit(checked: Change[]): Promise<void> {
    const { projectId, checkout, commitMessage: message, status, gitBusy } = this.state;
    if (!projectId || typeof status !== "object" || this.readOnly || gitBusy || !message.trim()) return;
    // A merge resolved to our side changes nothing and is still committed.
    if (checked.length === 0 && !(status.merging && status.changes.length === 0)) return;
    const here = () => this.state.projectId === projectId && this.state.checkout === checkout;
    this.store.set({ gitBusy: "commit", gitError: undefined });
    try {
      await this.transport.call("vcs.commit", {
        projectId,
        checkout,
        // A rename is committed with both of its paths.
        paths: checked.flatMap((c) => (c.from ? [c.from, c.path] : [c.path])),
        message,
        expectedHead: status.head || undefined,
      });
      if (here()) this.store.set({ commitMessage: "", unchecked: new Set() });
    } catch (e) {
      const err = e as HostError;
      const text = err.code === "conflict" ? "The branch moved since it was shown. Check the changes and commit again." : withDetail(err);
      if (here()) this.store.set({ gitError: text });
    }
    this.store.set({ gitBusy: undefined });
    await this.refreshStatus();
  }

  /** Pulls, and pushes only if the pull worked. */
  async pullThenPush(): Promise<void> {
    if (await this.git("pull")) await this.git("push");
  }

  // Says what a call that went unanswered means for the person.
  #failed(what: string, e: unknown): void {
    const err = e as HostError;
    if (err.code === "unavailable" && this.state.conn.status !== "connected") return; // the dialog says so
    this.say(`${what}: ${err.message}`);
  }

  /** Runs an action and says why it failed. Returns whether it succeeded. */
  async attempt(action: () => Promise<unknown>): Promise<boolean> {
    try {
      await action();
      return true;
    } catch (e) {
      const err = e as HostError;
      if (err.code === "unavailable" && this.state.conn.status !== "connected") return false; // the dialog says so
      const text =
        err.code === "forbidden" ? "This device can only watch"
        : err.code === "internal" ? `Something went wrong on ${this.machine}${err.detail ? ` (${err.detail})` : ""}`
        : err.message;
      this.say(text);
      return false;
    }
  }

  /* Layout */

  setLayout(layout: Layout): void {
    this.store.set({ layout, cursor: undefined });
    const id = this.state.projectId;
    if (id) this.#storage.setItem(layoutKey(id), JSON.stringify(layout));
  }

  open(tab: Tab): void {
    this.setLayout(openTab(this.state.layout, tab, groupsAllowed(this.state.width)));
    if (this.state.width === "narrow") this.store.set({ tool: undefined });
  }

  /** The CLI's own sign-in in a terminal, and the steps. */
  async signIn(): Promise<void> {
    this.open({ kind: "signinHelp" });
    this.open({ kind: "signin" });
    if (this.state.signinTerm || this.readOnly) return;
    await this.attempt(async () => {
      const t = await this.transport.call("term.open", { projectId: "", checkout: "", ...termSize });
      this.store.set({ signinTerm: t.id });
      await this.transport.call("term.input", { id: t.id, data: signInCommand + "\r" });
    });
  }

  openFile(path: string, line?: number, col?: number): void {
    this.open({ kind: "file", path, checkout: this.state.checkout, line, col });
  }

  /** A file tab's cursor is at the place it was opened at. */
  landed(tab: Tab): void {
    const layout = landTab(this.state.layout, tabId(tab));
    if (layout !== this.state.layout) this.setLayout(layout);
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

  focus(group: number, index?: number): void {
    const l = this.state.layout;
    const at = index ?? l.groups[group]!.active;
    if (l.focused === group && l.groups[group]!.active === at) return;
    this.setLayout(focusTab(l, group, at));
  }

  split(id: string): void {
    this.setLayout(splitRight(this.state.layout, id));
  }

  fileRef(tab: { path: string; checkout: string }): FileRef {
    return { projectId: this.state.projectId!, checkout: tab.checkout, path: tab.path };
  }

  /** Closes a tab, asking first if it holds unsaved text. A session keeps running. */
  close(id: string): void {
    const at = find(this.state.layout, id);
    if (!at) return;
    const tab = this.state.layout.groups[at.group]!.tabs[at.index]!;
    const shut = () => {
      if (tab.kind === "file" || tab.kind === "conflict") this.buffers.forget(fileKey(this.fileRef(tab)));
      const signinTerm = tab.kind === "signin" ? this.state.signinTerm : undefined;
      if (signinTerm) {
        this.store.set({ signinTerm: undefined });
        this.#dropTerminal(signinTerm);
        void this.attempt(() => this.transport.call("term.close", { id: signinTerm }));
      }
      this.setLayout(closeTab(this.state.layout, id));
    };
    if (tab.kind === "file" || tab.kind === "conflict") {
      const key = fileKey(this.fileRef(tab));
      const b = this.buffers.get(key);
      if (b && isDirty(b)) return this.store.set({ dialog: { kind: "unsaved", keys: [key], then: shut } });
    }
    shut();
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
      for (const key of Object.keys(this.buffers.store.get().all)) this.buffers.forget(key);
      this.#enter(id);
      then?.();
    };
    const keys = this.buffers.dirty().map((b) => fileKey(b.ref));
    if (keys.length > 0) this.store.set({ dialog: { kind: "unsaved", keys, then: go } });
    else go();
  }

  setCheckout(checkout: string): void {
    this.store.set({ checkout, status: undefined, ...noCommit(), treeTick: this.state.treeTick + 1 });
    void this.#watchProject();
  }

  /**
   * A file or folder of a checkout was deleted, or renamed to `to`. Its tabs
   * close; a renamed file's editor opens again at the new name. Unsaved text
   * is the caller's to ask about first.
   */
  pathMoved(checkout: string, path: string, to?: string): void {
    let layout = this.state.layout;
    const open = new Set(layout.groups.flatMap((g) => g.tabs.map(tabId)));
    for (const t of layout.groups.flatMap((g) => g.tabs)) {
      // What a commit changed stays as it was.
      const live = t.kind === "file" || t.kind === "compare" || (t.kind === "diff" && !t.commit) || t.kind === "conflict";
      if (!live || t.checkout !== checkout || !within(t.path, path)) continue;
      if (t.kind === "file" || t.kind === "conflict") this.buffers.forget(fileKey(this.fileRef(t)));
      const renamed: Tab | undefined = to !== undefined && t.kind === "file" ? { kind: "file", path: to + t.path.slice(path.length), checkout } : undefined;
      // A renamed file keeps its place among the tabs, unless it is open there already.
      if (renamed && !open.has(tabId(renamed))) {
        const id = tabId(t);
        layout = { ...layout, groups: layout.groups.map((g) => ({ ...g, tabs: g.tabs.map((x) => (tabId(x) === id ? renamed : x)) })) };
        open.add(tabId(renamed));
      } else layout = closeTab(layout, tabId(t));
    }
    this.setLayout(layout);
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
  checkoutRemoved(path: string): void {
    let layout = this.state.layout;
    for (const t of layout.groups.flatMap((g) => g.tabs)) {
      if (!("checkout" in t) || t.checkout !== path) continue;
      if (t.kind === "file" || t.kind === "conflict") this.buffers.forget(fileKey(this.fileRef(t)));
      layout = closeTab(layout, tabId(t));
    }
    this.setLayout(layout);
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
      return (e as Error).message;
    }
  }

  async renameProject(id: string, name: string): Promise<void> {
    await this.transport.call("projects.rename", { id, name });
    this.store.set({ projects: (await this.transport.call("projects.list", {})).projects });
  }

  async closeProject(id: string): Promise<void> {
    await this.attempt(async () => {
      const listed = (this.state.sessions ?? []).filter((s) => s.projectId === id);
      const sessions = listed.filter((s) => s.termId && s.state !== "exited");
      const { terminals } = await this.transport.call("term.list", { projectId: id });
      const remove = async () => {
        await this.transport.call("projects.close", { id });
        const { projects } = await this.transport.call("projects.list", {});
        this.store.set({ projects });
        if (this.state.projectId === id) {
          for (const key of Object.keys(this.buffers.store.get().all)) this.buffers.forget(key);
          this.#enter(projects[0]?.id);
        }
      };
      const end = async () => {
        // Those that have stopped are ended too: kept, they stayed listed
        // under Other folders as if still running.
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
        const keys = this.state.projectId === id ? this.buffers.dirty().map((b) => fileKey(b.ref)) : [];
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
  say(text: string): void {
    this.store.set({ toast: { title: "Flockdeck", text } });
  }

  /** Closes this dialog, and not one that has since taken its place. */
  closeDialog(dialog: State["dialog"]): void {
    if (this.state.dialog === dialog) this.store.set({ dialog: undefined });
  }

  /** The team outline beside the team's graph and roles. */
  showTeam(): void {
    this.showTool("team", false);
    this.open({ kind: "team" });
  }

  /** Checks in the tool window, the branch's diff, and the merge beside it. */
  showReview(checkout: string): void {
    this.store.set({ reviewCheckout: checkout });
    const merge: Tab = { kind: "merge", checkout };
    if (!find(this.state.layout, tabId(merge))) {
      this.open(merge);
      this.open({ kind: "review", checkout });
      // Beside the diff, where there is room for another group.
      if (this.state.layout.groups.length < groupsAllowed(this.state.width)) this.split(tabId(merge));
    }
    this.open({ kind: "review", checkout });
    this.showTool("review", false);
  }

  showTool(tool: Tool, toggle = true): void {
    this.store.set((s) => ({ tool: toggle && s.tool === tool ? undefined : tool }));
  }

  resize(px: number): void {
    const width = widthClass(px);
    if (width === this.state.width) return;
    this.store.set(isSmall(width) ? { width, tool: undefined, dockOpen: false } : { width });
  }

  setSizes(patch: { toolWidth?: number | undefined; dockHeight?: number; dockOpen?: boolean }): void {
    this.store.set(patch.toolWidth === undefined ? patch : { ...patch, toolWidth: clamp(patch.toolWidth, 200, 480) });
    const { toolWidth, dockHeight, dockOpen } = this.state;
    this.#storage.setItem("flockdeck.sizes", JSON.stringify({ toolWidth, dockHeight, dockOpen }));
  }

  showResults(view: "usages" | "problems"): void {
    this.store.set({ dockView: view });
    this.setSizes({ dockOpen: true });
  }

  /** Shows or hides the terminal; from the results it goes back to it. */
  async toggleDock(): Promise<void> {
    const open = !this.state.dockOpen || this.state.dockView !== "terminal";
    this.store.set({ dockView: "terminal" });
    this.setSizes({ dockOpen: open });
    if (open && this.state.dockTerms.length === 0) await this.openShell();
  }

  /** Opens a shell in the dock and returns its id, or nothing if it did not open. */
  async openShell(): Promise<string | undefined> {
    if (this.readOnly) return undefined;
    const { projectId = "", checkout } = this.state;
    let id: string | undefined;
    await this.attempt(async () => {
      const t = await this.transport.call("term.open", { projectId, checkout: projectId ? checkout : "", cols: termSize.cols, rows: 8 });
      this.store.set((s) => ({ dockTerms: [...s.dockTerms, t], dockActive: t.id }));
      id = t.id;
    });
    return id;
  }

  async closeShell(id: string): Promise<void> {
    await this.attempt(() => this.transport.call("term.close", { id }));
    this.store.set((s) => {
      const dockTerms = s.dockTerms.filter((t) => t.id !== id);
      return { dockTerms, dockActive: s.dockActive === id ? dockTerms.at(-1)?.id : s.dockActive };
    });
    this.#dropTerminal(id);
  }

  nextWaiting(step: 1 | -1): void {
    const tab = this.activeTab();
    // A session of a closed project cannot be opened here, and openSession
    // only says so: counted, it was the next one every time, and the others
    // were never reached.
    const { projects } = this.state;
    const reachable = (this.state.sessions ?? []).filter((s) => !projects || projects.some((p) => p.id === s.projectId));
    const next = nextWaiting(reachable, tab?.kind === "session" ? tab.sessionId : undefined, step);
    if (next) this.openSession(next.id);
  }
}
