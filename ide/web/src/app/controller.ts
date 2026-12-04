// The state of the window and everything that changes it. Components read the
// store and call these methods; none of them talks to the socket for state.
import type { Project, Session, StatusResult, Terminal } from "../../../proto/ts/proto.ts";
import { HostError, type ConnectionState, type Transport } from "../net/transport.ts";
import { Buffers, fileKey, isDirty, type FileRef } from "../files/buffers.ts";
import { nextWaiting } from "../sessions/model.ts";
import { createStore, type Store } from "./store.ts";
import {
  activeTab, clamp, closeTab, emptyLayout, find, focusTab, groupsAllowed, openTab, parseLayout, splitRight, tabId,
  widthClass, type Layout, type Tab, type Width,
} from "./layout.ts";

export type Tool = "files" | "sessions" | "needs" | "changes";

export interface Toast {
  title: string;
  text: string;
  sessionId?: string;
}

export type DialogSpec =
  | { kind: "confirm"; title: string; text: string; action: string; busy: string; danger?: boolean; run: () => Promise<void> }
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
  status: StatusResult | "nogit" | "nogitbinary" | undefined;
  layout: Layout;
  width: Width;
  tool: Tool | undefined;
  toolWidth: number | undefined;
  dockOpen: boolean;
  dockHeight: number;
  dockTerms: Terminal[];
  dockActive: string | undefined;
  command: { chip: string; find?: boolean } | undefined;
  dialog: DialogSpec | undefined;
  toast: Toast | undefined;
  cursor: Cursor | undefined;
  /** Rises when folders may have changed on disk. */
  treeTick: number;
  pushRejected: string | undefined;
}

export interface Storage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

export const memoryStorage = (): Storage => {
  const m = new Map<string, string>();
  return { getItem: (k) => m.get(k) ?? null, setItem: (k, v) => void m.set(k, v) };
};

const layoutKey = (id: string) => "flockdeck.layout." + id;

export class Controller {
  readonly store: Store<State>;
  readonly buffers: Buffers;
  readonly transport: Transport;
  #storage: Storage;
  #offs: (() => void)[] = [];
  #statusTimer: ReturnType<typeof setTimeout> | undefined;

  constructor(transport: Transport, storage: Storage = memoryStorage(), px = 1440) {
    this.transport = transport;
    this.#storage = storage;
    this.buffers = new Buffers(transport);
    const width = widthClass(px);
    const sizes = this.#json<{ toolWidth?: number; dockHeight?: number; dockOpen?: boolean }>("flockdeck.sizes") ?? {};
    this.store = createStore<State>({
      conn: transport.state, everConnected: false, projects: undefined, projectId: undefined, checkout: "",
      sessions: undefined, status: undefined, layout: emptyLayout(), width,
      tool: width === "narrow" || width === "phone" ? undefined : "files",
      toolWidth: sizes.toolWidth, dockHeight: sizes.dockHeight ?? 160,
      dockOpen: width === "narrow" || width === "phone" ? false : (sizes.dockOpen ?? false),
      dockTerms: [], dockActive: undefined, command: undefined, dialog: undefined, toast: undefined,
      cursor: undefined, treeTick: 0, pushRejected: undefined,
    });
    this.#offs.push(
      transport.watchState((conn) => this.#connection(conn)),
      transport.on("session.changed", (s) => this.#session(s)),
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
    if (transport.state.status === "connected") this.#connection(transport.state);
  }

  dispose(): void {
    clearTimeout(this.#statusTimer);
    this.#offs.forEach((off) => off());
  }

  get state(): State {
    return this.store.get();
  }

  get readOnly(): boolean {
    const c = this.state.conn;
    return c.status !== "connected" || c.hello.role !== "owner";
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
    this.store.set({ everConnected: true });
    // Events are not replayed, so everything is read again.
    void this.reload();
  }

  async reload(): Promise<void> {
    await this.attempt(async () => {
      const { projects } = await this.transport.call("projects.list", {});
      const wanted = this.state.projectId ?? this.#storage.getItem("flockdeck.project") ?? undefined;
      const id = projects.some((p) => p.id === wanted) ? wanted : projects[0]?.id;
      this.store.set({ projects });
      await this.loadSessions();
      if (id !== this.state.projectId) this.#enter(id);
      else await this.#watchProject();
      this.store.set((s) => ({ treeTick: s.treeTick + 1 }));
      for (const key of Object.keys(this.buffers.store.get().all)) void this.buffers.changedOnDisk(key);
    });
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
    await this.loadSessions();
    if (!this.state.sessions || this.state.sessions.some((s) => s.id === id)) return;
    for (const kind of ["session", "sessionInfo"] as const) this.setLayout(closeTab(this.state.layout, tabId({ kind, sessionId: id })));
  }

  #session(s: Session): void {
    const old = this.state.sessions?.find((x) => x.id === s.id);
    this.store.set((state) => ({
      sessions: old ? state.sessions!.map((x) => (x.id === s.id ? s : x)) : [...(state.sessions ?? []), s],
    }));
    if (s.state === "waiting" && old?.state !== "waiting" && !this.visibleSessions().includes(s.id)) {
      this.store.set({ toast: { title: "Flockdeck", text: `${s.name} is waiting${s.tool ? `: ${s.tool}` : ""}`, sessionId: s.id } });
    }
    this.refreshStatusSoon();
  }

  #enter(id: string | undefined): void {
    const layout = id ? parseLayout(this.#storage.getItem(layoutKey(id))) : emptyLayout();
    this.store.set({ projectId: id, checkout: "", layout, status: undefined, pushRejected: undefined, dockTerms: [], dockActive: undefined });
    if (id) this.#storage.setItem("flockdeck.project", id);
    void this.#watchProject();
  }

  // The shells live in the host, so a reloaded page finds them again.
  async #loadShells(projectId: string): Promise<void> {
    await this.attempt(async () => {
      const { terminals } = await this.transport.call("term.list", { projectId });
      if (this.state.projectId !== projectId) return;
      this.store.set((s) => ({
        dockTerms: terminals,
        dockActive: terminals.some((t) => t.id === s.dockActive) ? s.dockActive : terminals.at(-1)?.id,
      }));
    });
  }

  async #watchProject(): Promise<void> {
    const { projectId, checkout } = this.state;
    if (!projectId) return;
    await this.#loadShells(projectId);
    if (!this.watchOnly) await this.transport.call("files.watch", { projectId, checkout }).catch(() => {});
    await this.refreshStatus();
  }

  refreshStatusSoon(): void {
    clearTimeout(this.#statusTimer);
    this.#statusTimer = setTimeout(() => void this.refreshStatus(), 250);
  }

  async refreshStatus(): Promise<void> {
    const { projectId, checkout } = this.state;
    if (!projectId) return;
    try {
      const status = await this.transport.call("vcs.status", { projectId, checkout });
      if (this.state.projectId === projectId && this.state.checkout === checkout) this.store.set({ status });
    } catch (e) {
      const err = e as HostError;
      const notRepo = err.code === "not_found" && /not a git/i.test(err.message);
      if (err.code !== "git" && !notRepo) return;
      const missing = /not found|not recognized|executable/i.test(err.message + (err.detail ?? ""));
      this.store.set({ status: missing ? "nogitbinary" : "nogit" });
    }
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
      this.store.set({ toast: { title: "Flockdeck", text } });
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

  openFile(path: string, line?: number): void {
    this.open({ kind: "file", path, checkout: this.state.checkout, line });
  }

  openSession(sessionId: string): void {
    const s = this.state.sessions?.find((x) => x.id === sessionId);
    const tab: Tab = { kind: "session", sessionId };
    if (s && s.projectId !== this.state.projectId) this.switchProject(s.projectId, () => this.open(tab));
    else this.open(tab);
    this.store.set((st) => (st.toast?.sessionId === sessionId ? { toast: undefined } : {}));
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
      if (tab.kind === "file") this.buffers.forget(fileKey(this.fileRef(tab)));
      this.setLayout(closeTab(this.state.layout, id));
    };
    if (tab.kind === "file") {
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
    const l = this.state.layout;
    const shown = this.state.width === "narrow" || this.state.width === "phone" ? [l.groups[l.focused]!] : l.groups;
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
    this.store.set({ checkout, status: undefined, treeTick: this.state.treeTick + 1 });
    void this.#watchProject();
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
      const go = async () => {
        await this.transport.call("projects.close", { id });
        const { projects } = await this.transport.call("projects.list", {});
        this.store.set({ projects });
        if (this.state.projectId === id) {
          for (const key of Object.keys(this.buffers.store.get().all)) this.buffers.forget(key);
          this.#enter(projects[0]?.id);
        }
      };
      const keys = this.state.projectId === id ? this.buffers.dirty().map((b) => fileKey(b.ref)) : [];
      if (keys.length > 0) this.store.set({ dialog: { kind: "unsaved", keys, then: () => void this.attempt(go) } });
      else await go();
    });
  }

  /* Tool window, dock and overlays */

  showTool(tool: Tool, toggle = true): void {
    this.store.set((s) => ({ tool: toggle && s.tool === tool ? undefined : tool }));
  }

  resize(px: number): void {
    const width = widthClass(px);
    if (width === this.state.width) return;
    const small = width === "narrow" || width === "phone";
    this.store.set(small ? { width, tool: undefined, dockOpen: false } : { width });
  }

  setSizes(patch: { toolWidth?: number | undefined; dockHeight?: number; dockOpen?: boolean }): void {
    if (patch.toolWidth !== undefined) patch.toolWidth = clamp(patch.toolWidth, 200, 480);
    this.store.set(patch);
    const { toolWidth, dockHeight, dockOpen } = this.state;
    this.#storage.setItem("flockdeck.sizes", JSON.stringify({ toolWidth, dockHeight, dockOpen }));
  }

  async toggleDock(): Promise<void> {
    const open = !this.state.dockOpen;
    this.setSizes({ dockOpen: open });
    if (open && this.state.dockTerms.length === 0) await this.openShell();
  }

  async openShell(): Promise<void> {
    const { projectId, checkout } = this.state;
    if (!projectId || this.readOnly) return;
    await this.attempt(async () => {
      const t = await this.transport.call("term.open", { projectId, checkout, cols: 80, rows: 8 });
      this.store.set((s) => ({ dockTerms: [...s.dockTerms, t], dockActive: t.id }));
    });
  }

  async closeShell(id: string): Promise<void> {
    await this.attempt(() => this.transport.call("term.close", { id }));
    this.store.set((s) => {
      const dockTerms = s.dockTerms.filter((t) => t.id !== id);
      return { dockTerms, dockActive: s.dockActive === id ? dockTerms.at(-1)?.id : s.dockActive };
    });
  }

  nextWaiting(step: 1 | -1): void {
    const tab = this.activeTab();
    const next = nextWaiting(this.state.sessions ?? [], tab?.kind === "session" ? tab.sessionId : undefined, step);
    if (next) this.openSession(next.id);
  }
}
