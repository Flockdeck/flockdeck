// What only the desktop window has: its panes, tabs and shells, the
// language servers, run configurations, the debugger, tests, live templates
// and the trail of places visited. Its code comes with the desktop window (app/Shell.tsx), which
// attaches it to the controller, so a phone never loads it.
import type { Project, Terminal } from "../../../proto/ts/proto.ts";
import type { DockView, State } from "../app/controller.ts";
import type { Tab } from "../app/layout.ts";
import type { Storage } from "../app/storage.ts";
import type { Store } from "../app/store.ts";
import { Debug } from "../debug/debug.ts";
import { Lsp } from "../editor/lsp/model.ts";
import type { Buffers, FileRef } from "../files/buffers.ts";
import type { Transport } from "../net/transport.ts";
import { Nav } from "../nav/nav.ts";
import type { Place } from "../nav/places.ts";
import { EditorTabs } from "./editor.ts";
import { DeskPanes } from "./panes.ts";
import { Runs } from "../runs/runs.ts";
import { Shells } from "../term/shells.ts";
import { Templates } from "../templates/model.ts";
import { Tests } from "../testing/tests.ts";

/** What the desk needs of the window it belongs to. The controller is one. */
export interface DeskHost {
  readonly store: Store<State>;
  readonly transport: Transport;
  readonly storage: Storage;
  readonly buffers: Buffers;
  readOnly(): boolean;
  watchOnly(): boolean;
  say(text: string): void;
  attempt(action: () => Promise<unknown>): Promise<boolean>;
  /** Says what failed, and why. */
  failed(what: string, e: unknown): void;
  /** The caret's place, in the file on screen. */
  here(): Place | undefined;
  activeTab(): Tab | undefined;
  project(): Project | undefined;
  open(tab: Tab): void;
  showDock(view: DockView): void;
  /** Puts a terminal in the dock and shows it there, in place of earlier. */
  dockTerminal(t: Terminal, earlier: string | undefined): void;
  replaceProject(changed: Project): void;
  fileRef(tab: { path: string; checkout: string }): FileRef;
  /** A tab closed: what goes with it beyond the tab itself, such as the sign-in terminal. */
  tabClosed(tab: Tab): void;
  /** Tells the terminal views that this terminal is closed. */
  dropTerminal(id: string): void;
}

export class Desk {
  readonly panes: DeskPanes;
  readonly tabs: EditorTabs;
  readonly shells: Shells;
  readonly lsp: Lsp;
  readonly runs: Runs;
  readonly nav: Nav;
  readonly debug: Debug;
  readonly tests: Tests;
  readonly templates: Templates;
  readonly #h: DeskHost;
  readonly #offs: (() => void)[];

  constructor(h: DeskHost) {
    this.#h = h;
    const { store, transport, storage } = h;
    const readOnly = () => h.readOnly();
    const watchOnly = () => h.watchOnly();
    const say = (text: string) => h.say(text);
    const attempt = (action: () => Promise<unknown>) => h.attempt(action);
    const dockTerminal = (t: Terminal, earlier: string | undefined) => h.dockTerminal(t, earlier);
    const here = () => ({ projectId: store.get().projectId ?? "", checkout: store.get().checkout });
    this.panes = new DeskPanes({ store, storage, open: (tab) => h.open(tab), closeIfOpen: (id) => this.tabs.closeIfOpen(id) });
    this.tabs = new EditorTabs({
      store, storage, buffers: h.buffers, say,
      fileRef: (tab) => h.fileRef(tab),
      movedOut: () => this.panes.movedOut(),
      tabClosed: (tab) => h.tabClosed(tab),
    });
    this.shells = new Shells({ store, transport, readOnly, attempt, dropTerminal: (id) => h.dropTerminal(id) });
    this.lsp = new Lsp(transport, h.buffers, () => !h.readOnly());
    this.nav = new Nav({ storage, here: () => h.here(), show: (p) => this.tabs.show(p), say });
    this.runs = new Runs({ store, transport, readOnly, attempt, say, dockTerminal, showDock: () => h.showDock("terminal"), showList: () => h.open({ kind: "runs" }) });
    this.debug = new Debug({
      transport, readOnly, attempt, say, storage, here, watchOnly, dockTerminal,
      caret: () => h.here(),
      showDebug: () => h.showDock("debug"),
      show: (p) => h.open({ kind: "file", path: p.path, checkout: p.checkout, line: p.line }),
    });
    this.templates = new Templates(transport);
    this.tests = new Tests({
      transport, readOnly, attempt, say, here, watchOnly,
      runs: () => store.get().runs,
      showTests: () => h.showDock("tests"),
      rerunOnSave: () => !!h.project()?.rerunOnSave,
      replaceProject: (p) => h.replaceProject(p),
    });
    this.#offs = [
      this.tabs.closeSettledCompares(),
      transport.on("settings.changed", () => void this.debug.findAdapters()),
      transport.on("templates.changed", () => void this.templates.load().catch(() => undefined)),
      transport.on("debug.state", (e) => void this.debug.changed(e)),
      transport.on("debug.breakpointsChanged", (e) => void this.debug.breakpointsChanged(e.projectId)),
      transport.on("tests.changed", (e) => void this.tests.changed(e)),
      transport.on("runs.changed", (e) => e.projectId === store.get().projectId && void this.runs.load(e.projectId)),
      // The file on screen is the one seen last, however it came there.
      store.subscribe(() => {
        const tab = h.activeTab();
        if (tab?.kind === "file") this.nav.visited(tab);
      }),
    ];
  }

  dispose(): void {
    this.lsp.dispose();
    this.#offs.forEach((off) => off());
  }

  /** Reads what the host keeps for this window once connected. A watcher keeps the defaults. */
  async connected(): Promise<void> {
    if (this.#h.watchOnly()) return;
    await this.templates.load().catch((e) => this.#h.failed("Your live templates could not be read", e));
  }

  /** Starts the trail of places for the project being entered. First, so the files of its layout count for it. */
  enter(projectId: string | undefined): void {
    this.nav.enter(projectId);
  }

  /** Reads the open project's shells, run configurations, debugger, tests and language servers. */
  watch(): Promise<unknown> {
    const { projectId, checkout } = this.#h.store.get();
    return Promise.all([
      this.shells.load(projectId ?? ""),
      this.runs.load(projectId ?? ""),
      this.debug.load(projectId ?? ""),
      this.tests.load(projectId ?? ""),
      projectId && this.lsp.load(projectId, checkout),
    ]);
  }

  /** Counts a jump from the caret's place, as a file tab opens. */
  opening(tab: Extract<Tab, { kind: "file" }>): void {
    this.nav.opening(this.#h.here(), tab);
  }

  /** Reformats a file with its language server before it is saved. */
  format(ref: FileRef): Promise<void> {
    return this.lsp.formatBuffer(ref);
  }

  /** Runs the latest tests again after a save, in a project that asks for it. */
  saved(projectId: string): void {
    this.tests.saved(projectId);
  }

  /** Asks for a mnemonic, a digit or letter, for a bookmark on the caret's line. */
  askBookmarkMnemonic(): void {
    const here = this.nav.mnemonicHere();
    if (!here) return this.#h.say("Put the caret on a line of a file to bookmark it.");
    this.#h.store.set({
      dialog: {
        kind: "rename",
        title: `Bookmark line ${here.place.line} with a mnemonic`,
        value: here.mnemonic ?? "",
        label: "Digit or letter",
        action: "Bookmark",
        run: async (m) => this.nav.setMnemonic(here.place, m),
      },
    });
  }
}
