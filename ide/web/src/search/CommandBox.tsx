// Files, sessions, actions, text in files and find in terminal.
import { useEffect, useId, useMemo, useRef, useState } from "preact/hooks";
import type { LSPSymbol, SearchHit, Session } from "../../../proto/ts/proto.ts";
import { Announce, Button, Placeholder, Segmented, trapTab } from "../controls/index.ts";
import { plural, visible } from "../app/text.ts";
import { isMac, useApp, useAppPick } from "../app/ctx.ts";
import { errorText } from "../app/errors.ts";
import { copyOrSay } from "../app/bits.tsx";
import { ToolHeader } from "../dock/ToolHeader.tsx";
import type { Controller } from "../app/controller.ts";
import { tabId } from "../app/layout.ts";
import { tabLayoutItems, tabTitle } from "../app/TabStrip.tsx";
import { focusResultsSoon, toolShortcut, worktreesShortcut } from "../app/dockfocus.ts";
import { refocus } from "../controls/opener.ts";
import { bindingOf, changedOn, comboLabel, type Shortcut, shortcutList } from "../settings/keys.ts";
import { goToLineKey, shortcutAction } from "../app/shortcuts.ts";
import { inDesktopWindow } from "../devices/model.ts";
import { perform } from "../app/perform.ts";
import { alsoWords, findWords } from "./words.ts";
import { gitActions } from "./gitactions.ts";
import { viewMenuItems } from "../app/viewmenus.ts";
import { pages } from "../settings/pages.tsx";
import { readConversation, sessionMenu } from "../sessions/actions.ts";
import { SearchWhole } from "../term/SearchWhole.tsx";
import { stateLine, switchOrder } from "../sessions/model.ts";
import { heldTerminal, matchText } from "../term/held.ts";
import { byFile, capped, capText, chips, hitMatch, lineQuery, lists, sections, textSearch, type Chip, type SearchState } from "./search.ts";
import { useMask, useModes } from "./mask.ts";
import { useFileNames } from "./names.ts";
import { goToLine } from "./open.ts";
import { scopeText } from "./scope.ts";
import "./command.css";
import { MaskField } from "./MaskField.tsx";
import { ModeBoxes } from "./ModeBoxes.tsx";
import { useStore } from "../app/store.ts";
import { heldLine } from "../files/buffers.ts";
import { markNamed, sameFile, type FilePlace, type Place } from "../nav/places.ts";
import { reference } from "../files/ops.ts";
import { baseOf, dirOf } from "../files/paths.ts";
import { fileHistoryItems } from "../gitlog/model.ts";
import { paneIds, paneNames, places, samePlace } from "../dock/model.ts";
import { moveAndFocus } from "../dock/Options.tsx";
import { panesOf } from "../desk/panes.ts";

const label = (id: Shortcut) => shortcutList.find((s) => s.id === id)!.label;

interface Row {
  kind: "File" | "Symbol" | "Session" | "Action" | "Setting" | "Text" | "Line";
  label: string;
  detail: string;
  run: () => void;
  /** The part of the label a text search matched, from and to. */
  mark?: [number, number] | undefined;
  /** Why an action cannot run now: it is listed, with this, and not run. */
  off?: string | undefined;
  /** A text match's file and line: the matches are listed under each file's head. */
  at?: { path: string; line: number };
  /** Other words a setting is found by, as Settings' own search finds it. */
  also?: readonly string[] | undefined;
}

/** Where the actions chosen last are kept, newest first. */
const recentActionsKey = "flockdeck.recentActions";
const keptActions = 20;

export function recentActions(storage: Controller["storage"]): string[] {
  try {
    const v = JSON.parse(storage.getItem(recentActionsKey) ?? "[]") as unknown;
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : [];
  } catch {
    return [];
  }
}

function rememberAction(storage: Controller["storage"], label: string): void {
  storage.setItem(recentActionsKey, JSON.stringify([label, ...recentActions(storage).filter((x) => x !== label)].slice(0, keptActions)));
}

/** A row's label, with what a text search matched in it marked. */
function RowLabel({ row }: { row: Row }) {
  if (!row.mark) return <span class="ellipsis">{row.label}</span>;
  const [from, to] = row.mark;
  return (
    <span class="ellipsis">
      {row.label.slice(0, from)}
      <mark class="command-match">{row.label.slice(from, to)}</mark>
      {row.label.slice(to)}
    </span>
  );
}

/** A text search's hit as a row: its line without the indent, the match marked. */
function hitRow(app: Controller, h: SearchHit, q: Parameters<typeof hitMatch>[2]): Row {
  const label = h.text.trim();
  const indent = h.text.length - h.text.trimStart().length;
  const m = hitMatch(h.text, h.col, q);
  const mark: [number, number] | undefined = m && [Math.max(0, m[0] - indent), Math.min(label.length, m[1] - indent)];
  return { kind: "Text", label, detail: "", at: { path: h.path, line: h.line }, run: () => app.openFile(h.path, h.line, h.col), mark: mark && mark[0] < mark[1] ? mark : undefined };
}

/** Search, opened to take a line number of the file on screen. */
function actions(app: Controller): Row[] {
  const out: Row[] = [];
  const add = (label: string, run: () => void, detail = "", off?: string) => out.push({ kind: "Action", label, detail, run, off });
  const keys = (id: Shortcut) => comboLabel(bindingOf(id, changedOn(app.state.settings)), isMac());
  // Only an Owner can: listed for a Watch device too, with why.
  const owner = app.whyReadOnly;
  add("New session", () => app.open({ kind: "newSession" }));
  add("Sign in to Claude", () => void app.signIn());
  add("Projects", () => app.open({ kind: "projects" }));
  add("New shell", () => void app.openShell(), "", owner);
  // Every tool window with a key, as its key opens it.
  for (const x of shortcutList) {
    const a = shortcutAction(x.id, "other");
    if (a?.type === "tool") add(x.label, () => (a.tool === "worktrees" ? worktreesShortcut(app) : toolShortcut(app, a.tool)), keys(x.id));
  }
  add(label("goToSymbol"), () => app.store.set({ command: { chip: "Symbols" } }), keys("goToSymbol"));
  add(label("findInFiles"), () => app.store.set({ command: { chip: "Text in files" } }), keys("findInFiles"));
  add(label("replace"), () => app.open({ kind: "replace" }), keys("replace"), owner);
  add("Needs you", () => app.showTool("needs", false));
  add(label("back"), () => app.desk.nav.go(-1), keys("back"));
  add(label("forward"), () => app.desk.nav.go(1), keys("forward"));
  add(label("recentFiles"), () => app.store.set({ command: { chip: "Recent files" } }), keys("recentFiles"));
  add(label("recentLocations"), () => app.store.set({ command: { chip: "Recent locations" } }), keys("recentLocations"));
  add(label("toggleBookmark"), () => app.desk.nav.toggleBookmark(), keys("toggleBookmark"));
  add(label("mnemonicBookmark"), () => app.desk.askBookmarkMnemonic(), keys("mnemonicBookmark"));
  add(label("bookmarks"), () => app.store.set({ command: { chip: "Bookmarks" } }), keys("bookmarks"));
  if (app.desk.nav.store.get().bookmarks.length) add("Delete all bookmarks", () => app.desk.nav.clearBookmarks());
  add("TODO", () => (app.showDock("todo"), focusResultsSoon()));
  add("Bookmarks view", () => (app.showDock("bookmarks"), focusResultsSoon()));
  add(label("problems"), () => (app.showDock("problems"), focusResultsSoon()), keys("problems"));
  add("Run configurations", () => app.open({ kind: "runs" }));
  add(label("rerun"), () => void app.desk.runs.rerun(), keys("rerun"), owner);
  add(label("runToCursor"), () => void app.desk.debug.runToCursor(), keys("runToCursor"), owner);
  add(label("evaluate"), () => app.desk.debug.askEvaluate(""), keys("evaluate"), owner);
  for (const r of app.state.runs) add(`Run ${r.name}`, () => void app.desk.runs.start(r), r.command, owner);
  for (const g of gitActions(app, isMac() ? "Cmd+Enter" : "Ctrl+Enter")) add(g.label, g.run, g.detail, g.off);
  add(label("dock"), () => void app.toggleDock(), keys("dock"));
  add(label("splitRight"), () => app.splitFocused(), keys("splitRight"));
  add("Keyboard shortcuts", () => perform(app, { type: "help" }), "F1");
  add("Reset layout", () => app.resetLayout());
  for (const p of paneIds) {
    const here = panesOf(app.state).place[p];
    for (const x of places) if (!samePlace(x.place, here)) add(`Move ${paneNames[p]} to ${x.label}`, () => moveAndFocus(app, p, x.place));
  }
  add(label("waitingNext"), () => app.nextWaiting(1), keys("waitingNext"));
  add(label("waitingPrev"), () => app.nextWaiting(-1), keys("waitingPrev"));
  add(label("sessionNext"), () => app.nextSession(1), keys("sessionNext"));
  add(label("sessionPrev"), () => app.nextSession(-1), keys("sessionPrev"));
  add(label("settings"), () => app.openSettings(), keys("settings"));
  for (const page of pages) add(`Settings: ${page.label}`, () => app.openSettings(page.id));
  if (app.state.projectId) add("New scratch file...", () => app.newScratch(), "", owner);
  if (app.activeTab()?.kind === "file") add("Go to line", () => goToLine(app), inDesktopWindow() ? comboLabel(goToLineKey(isMac()), isMac()) : "");
  const shownFile = app.activeTab();
  if (shownFile?.kind === "file") {
    add(label("save"), () => perform(app, { type: "save" }), keys("save"), owner);
    add(label("selectInFiles"), () => app.selectInFiles(shownFile), keys("selectInFiles"));
    const line = app.state.cursor?.line ?? 1;
    add("Copy reference", () => void copyOrSay(reference(shownFile.path, line), (t) => app.say(t)), "path:line");
    add("Copy path", () => void copyOrSay(shownFile.path, (t) => app.say(t)));
  }
  const id = app.activeTabId();
  const tab = app.activeTab();
  const strip = app.state.layout.groups.find((g) => g.tabs.some((t) => tabId(t) === id))?.tabs ?? [];
  if (tab) for (const m of tabLayoutItems(app, tab, strip)) if (!m.disabled && m.label !== "Close" && m.label !== "Reopen closed tab") add(m.label, m.run);
  // Each closed tab, newest first, also with no tab open.
  for (const closed of app.closedTabs().slice(0, 5)) add(`Reopen ${tabTitle(app, closed).title}`, () => app.reopenClosed(closed), "closed tab");
  if (tab?.kind === "file") for (const m of fileHistoryItems((t) => app.open(t), tab.checkout, tab.path)) add(m.label, m.run, tab.path);
  const s = tab?.kind === "session" ? app.state.sessions?.find((x) => x.id === tab.sessionId) : undefined;
  if (s) for (const m of sessionMenu(app, s)) if (!m.disabled) add(m.label, m.run, s.name);
  // What the menus of the views on screen offer for their rows in hand.
  for (const { what, item } of viewMenuItems(app)) if (!item.disabled && !(item.owner && app.watchOnly)) add(item.label, item.run, what);
  return out;
}

/** Each setting, as Search finds it: its name, and the page it is on. */
function settingRows(app: Controller): Row[] {
  return pages.flatMap((p) => p.settings.map((s): Row => ({ kind: "Setting", label: s, detail: p.label, run: () => app.openSettings(p.id), also: p.aliases?.[s] })));
}

/** The terminal "Find in terminal" searches: the one it was opened on, or the one on screen. */
function findTarget(app: Controller): { id: string } | undefined {
  const asked = app.state.command?.term;
  if (asked) return { id: asked };
  const tab = app.activeTab();
  const s = tab?.kind === "session" ? app.state.sessions?.find((x) => x.id === tab.sessionId) : undefined;
  if (s?.termId) return { id: s.termId };
  const { dockActive } = app.state;
  return app.paneShown("terminal") && dockActive ? { id: dockActive } : undefined;
}

function FindInTerminal({ focus }: { focus: boolean }) {
  const app = useApp();
  const [query, setQuery] = useState("");
  const [count, setCount] = useState<[number, number]>();
  const input = useRef<HTMLInputElement>(null);
  const target = findTarget(app);
  // Only a terminal on screen can be searched, and on screen it is held.
  const held = target && heldTerminal(app, target.id);
  const session = target && app.state.sessions?.find((s) => s.termId === target.id);
  useEffect(() => held?.onMatches((i, n) => setCount([i, n])), [target?.id]);
  useEffect(() => {
    if (focus) input.current?.focus();
  }, [focus]);
  if (!held) return null;
  return (
    <div class="command-find">
      <label for="find-term">Find in terminal</label>
      <input
        id="find-term"
        ref={input}
        class="input grow"
        value={query}
        onInput={(e) => {
          setQuery(e.currentTarget.value);
          held.find(e.currentTarget.value, true);
        }}
        onKeyDown={(e) => {
          if (e.key === "Enter") {
            e.preventDefault();
            e.stopPropagation();
            held.find(query, !e.shiftKey);
          }
        }}
      />
      <span class="muted" aria-live="polite">
        {matchText(query, count, app.state.settings.terminal.scrollback)}
      </span>
      <SearchWhole
        small
        query={query}
        count={count}
        session={session}
        open={(find) => (app.store.set({ command: undefined }), readConversation(app, session!.projectId, { conversationId: session!.conversationId, title: session!.name }, find))}
      />
    </div>
  );
}

// A search waits this long after the last key.
const typingPause = 200;

/** "12 matches in 3 files". */
export const matchCount = (hits: readonly { path: string }[]) => `${plural(hits.length, "match", "matches")} in ${plural(new Set(hits.map((h) => h.path)).size, "file")}`;

/** Search, as the popup. */
export function CommandBox() {
  return <Search docked={false} />;
}

/** Search as a pane, which stays open after a result is chosen and keeps its query. */
export function SearchPane() {
  return <Search docked />;
}

function Search({ docked }: { docked: boolean }) {
  const app = useApp();
  const picked = useAppPick("command", "projectId", "checkout", "sessions", "conn", "layout", "settings", "runs", "panes", "dockActive", "repos", "projects");
  const { projectId, checkout, sessions = [], conn } = picked;
  // The pane is not opened with a search: the popup's request is the popup's.
  const command = docked ? undefined : picked.command;
  const ids = useId();
  const [query, setQuery] = useState(command?.query ?? "");
  const [chip, setChip] = useState<Chip>((command?.chip as Chip) ?? "Everything");
  const [at, setAt] = useState(0);
  const [modes, setModes] = useModes();
  const { caseSensitive, regex, wholeWord } = modes;
  const [mask, setMask] = useMask(projectId, command?.mask);
  // An action can open the search again as it closes, as Go to line and
  // Find in files do: what it asks for replaces what was typed.
  useEffect(() => {
    if (!command) return;
    setChip(command.chip as Chip);
    if (command.query !== undefined) setQuery(command.query);
    setAt(0);
  }, [command]);
  const [hits, setHits] = useState<SearchHit[]>([]);
  const [searching, setSearching] = useState<SearchState>("done");
  const field = useRef<HTMLInputElement>(null);
  const [symbols, setSymbols] = useState<LSPSymbol[]>([]);
  const [symbolNote, setSymbolNote] = useState<string>();
  const box = useRef<HTMLDivElement>(null);
  const nav = useStore(app.desk.nav.store);
  const opener = useMemo(() => document.activeElement as HTMLElement | null, []);
  const close = () => !docked && app.store.set({ command: undefined });

  useEffect(() => {
    if (docked) return;
    if (!command?.find) field.current?.focus();
    // What opened the search can be gone: "Find in terminal" in a session menu
    // closes with the menu.
    return () => {
      const found = findTarget(app)?.id;
      refocus(opener, found && `[data-terminal="${found}"] textarea`, "main.groups [role=tab][aria-selected=true]");
    };
  }, []);

  const names = useFileNames(app, projectId, checkout, query, typingPause);

  const text = chip === "Text in files";
  useEffect(() => {
    setHits([]);
    setSearching("done");
    if (!text || !projectId || !query) return;
    let search: { cancel(): void } | undefined;
    const t = setTimeout(() => {
      search = textSearch(app.transport, { projectId, checkout, query, caseSensitive, regex, wholeWord, mask }, (h, state) => {
        setHits(h);
        setSearching(state);
      });
    }, typingPause);
    // Typing cancels the running search.
    return () => {
      clearTimeout(t);
      search?.cancel();
    };
  }, [text, query, caseSensitive, regex, wholeWord, mask, projectId, checkout]);

  // Symbols are asked for under their own filter, which can start a server,
  // and under Everything once a server of the checkout runs.
  const { servers } = useStore(app.desk.lsp.store);
  const serving = Object.values(servers).some((s) => s.projectId === projectId && (s.checkout ?? "") === checkout && s.state === "running");
  const askSymbols = chip === "Symbols" || (chip === "Everything" && serving && query.trim().length >= 2);
  useEffect(() => {
    setSymbols([]);
    setSymbolNote(undefined);
    if (!askSymbols || !projectId || !query.trim()) return;
    let stale = false;
    setSymbolNote("Searching...");
    const t = setTimeout(() => {
      app.desk.lsp.searchSymbols(projectId, checkout, query).then(
        (r) => {
          if (stale) return;
          setSymbols(r.symbols);
          setSymbolNote(r.symbols.length === 0 ? "No matches" : r.truncated ? "More results. Narrow the search." : undefined);
        },
        (e: unknown) => !stale && setSymbolNote(errorText(e, app.machine)),
      );
    }, typingPause);
    return () => {
      stale = true;
      clearTimeout(t);
    };
  }, [askSymbols, chip, query, projectId, checkout]);

  const symbolRows = (list: LSPSymbol[]): Row[] =>
    list.map((s) => {
      const { path, range } = s.location;
      return {
        kind: "Symbol",
        label: s.container ? `${s.container}.${s.name}` : s.name,
        detail: `${path}:${range.start.line + 1}`,
        run: () => app.open({ kind: "file", path, checkout, line: range.start.line + 1, col: range.start.character + 1 }),
      };
    });

  const rows = (): Row[] => {
    const go = lineQuery(query);
    const tab = app.activeTab();
    if (go !== undefined && tab?.kind === "file") {
      return [{ kind: "Line", label: `Go to line ${go}`, detail: visible(tab.path), run: () => app.open({ ...tab, line: go }) }];
    }
    // A colon alone waits for the line number.
    if (query === ":" && tab?.kind === "file") return [];
    if (chip === "Symbols") return symbolRows(symbols);
    if (text) {
      // Each file's matches together, under its head.
      return byFile(hits).flatMap((f) => f.hits.map((h) => hitRow(app, h, { query, caseSensitive, regex, wholeWord })));
    }
    if (chip === "Recent files" || chip === "Recent locations" || chip === "Bookmarks") return listRows(chip);
    const sessionRows = (list: typeof sessions): Row[] =>
      list.map((s) => ({ kind: "Session", label: s.name, detail: stateLine(s), run: () => app.openSession(s.id) }));
    const fileRows = (list: string[]): Row[] =>
      list.map((p) => ({ kind: "File", label: visible(baseOf(p)), detail: visible(dirOf(p)), run: () => app.openFile(p) }));
    const ordered = switchOrder(sessions, app.recentSessions(), tab?.kind === "session" ? tab.sessionId : undefined);
    // The files of this checkout seen last, newest first, then those open in tabs; not the one on screen.
    const shownFile = tab?.kind === "file" ? tab.path : undefined;
    const recent = [
      ...new Set([
        ...nav.files.filter((f) => f.checkout === checkout).map((f) => f.path),
        ...app.state.layout.groups.flatMap((g) => g.tabs).flatMap((t) => (t.kind === "file" && t.checkout === checkout ? [t.path] : [])),
      ]),
    ].filter((p) => p !== shownFile);
    if (query === "" && chip === "Everything") return [...sessionRows(ordered), ...fileRows(recent)];
    // An action chosen lately comes before others that match as well, the newest first.
    const usedLately = new Map(recentActions(app.storage).map((l, i) => [l, 9 - i * 0.4]));
    // A recent file comes before others that match as well, the newest first.
    const recency = new Map(recent.map((p, i) => [p, 5 - i / 1000]));
    const wanted = (c: Chip) => chip === "Everything" || chip === c;
    return sections<Row>(query, [
      ...(wanted("Sessions") ? [{ items: ordered, text: (s: Session) => s.name, rows: sessionRows, limit: 10 }] : []),
      ...(wanted("Files") ? [{ items: names.value ?? [], text: (p: string) => p, rows: fileRows, limit: 30, boost: (p: string) => recency.get(p) ?? 0 }] : []),
      ...(wanted("Actions") ? [{ items: actions(app), text: (a: Row) => findWords(a.label, query), rows: (l: Row[]) => l, limit: chip === "Actions" ? 50 : 8, boost: (a: Row) => usedLately.get(a.label) ?? 0, prose: true }] : []),
      ...(chip === "Everything" ? [{ items: settingRows(app), text: (a: Row) => alsoWords(a.label, a.also, query), rows: (l: Row[]) => l, limit: 5, prose: true }] : []),
      ...(chip === "Everything" && symbols.length ? [{ items: symbols, text: (s: LSPSymbol) => s.name, rows: symbolRows, limit: 8 }] : []),
    ]);
  };
  // The text of a line of a file the editor holds, to show beside its place.
  const lineText = (p: Place) => heldLine(app.buffers.store.get().all, { projectId: projectId ?? "", checkout: p.checkout, path: p.path }, p.line);
  function listRows(which: (typeof lists)[number]): Row[] {
    if (which === "Recent files") {
      // The file on screen is not listed, so Enter goes back to the one before.
      const tab = app.activeTab();
      const files = nav.files.filter((f) => tab?.kind !== "file" || !sameFile(f, tab));
      const rows = (l: FilePlace[]) => l.map((f): Row => ({ kind: "File", label: visible(baseOf(f.path)), detail: visible(dirOf(f.path)), run: () => app.open({ kind: "file", path: f.path, checkout: f.checkout }) }));
      return sections<Row>(query, [{ items: files, text: (f: FilePlace) => f.path, rows, limit: 50 }]);
    }
    const places = which === "Bookmarks" ? nav.bookmarks : nav.locations;
    const rows = (l: Place[]) =>
      l.map((p): Row => ({
        kind: "Line",
        label: `${p.mnemonic ? `${p.mnemonic}  ` : ""}${visible(baseOf(p.path))}:${p.line}`,
        detail: lineText(p) || visible(dirOf(p.path)),
        run: () => app.open({ kind: "file", checkout: p.checkout, path: p.path, line: p.line, col: p.col }),
      }));
    // A bookmark's mnemonic typed alone puts it first, for Enter to go to.
    const named = which === "Bookmarks" ? markNamed(places, query) : undefined;
    // not shown: the text a query is matched against
    const rest = sections<Row>(query, [{ items: places.filter((p) => p !== named), text: (p: Place) => `${p.path}:${p.line} ${lineText(p)}`, rows, limit: 50 }]);
    return named ? [...rows([named]), ...rest] : rest;
  }
  const list = rows();
  const selected = Math.min(at, Math.max(0, list.length - 1));

  const choose = (row: Row | undefined) => {
    if (!row) return;
    // One that cannot run says why, and the search stays open.
    if (row.off) return app.say(`${row.label}: ${row.off}.`);
    if (row.kind === "Action") rememberAction(app.storage, row.label);
    close();
    row.run();
  };

  const onKeyDown = (e: KeyboardEvent) => {
    // The popup is modal: Tab stays among its filters, and Esc still reaches it.
    if (!docked) trapTab(e, box.current);
    if (e.key === "Escape" && !docked) close();
    else if (e.key === "ArrowDown") setAt(Math.min(selected + 1, list.length - 1));
    else if (e.key === "ArrowUp") setAt(Math.max(selected - 1, 0));
    else if (e.key === "Enter" && e.target === field.current) choose(list[selected]);
    else return;
    e.preventDefault();
    e.stopPropagation();
  };

  useEffect(() => {
    box.current?.querySelector(".is-selected")?.scrollIntoView({ block: "nearest" });
  }, [selected]);

  let note: string | undefined;
  if (conn.status !== "connected") note = "Not connected";
  else if (chip === "Symbols") note = symbolNote;
  else if (text && typeof searching === "object") note = `Search failed: ${errorText(searching.error, app.machine)}`;
  else if (text && searching === "running") note = "Searching...";
  else if (text && capped(hits)) note = capText;
  else if (list.length === 0 && !query && chip === "Bookmarks") note = `No bookmarks. ${comboLabel(bindingOf("toggleBookmark", changedOn(app.state.settings)), isMac())} bookmarks the caret's line.`;
  else if (list.length === 0 && !query && (chip === "Recent files" || chip === "Recent locations")) note = "Nothing yet. Files and places you open are listed here.";
  else if (list.length === 0 && query === ":" && app.activeTab()?.kind === "file") note = "Type a line number, then press Enter.";
  else if (list.length === 0 && (query || !text)) note = query ? `No matches for "${query}".` : "No matches";

  // How many matches each file has, for its head.
  const perFile = new Map<string, number>();
  for (const row of list) if (row.at) perFile.set(row.at.path, (perFile.get(row.at.path) ?? 0) + 1);

  // How much a text search found, as it finds it.
  const found = text && hits.length > 0 ? matchCount(hits) : undefined;

  const body = (
    <>
      <input
        ref={field}
        class="input input-query"
        role="combobox"
        aria-expanded="true"
        aria-controls={ids + "-results"}
        aria-activedescendant={list.length ? `${ids}-${selected}` : undefined}
        aria-label="Go to file, symbol, session or action"
        placeholder="Go to file, symbol, session or action"
        value={query}
        onInput={(e) => {
          setQuery(e.currentTarget.value);
          setAt(0);
        }}
      />
      <div class="command-chips">
        <Segmented label="Filter" value={chip} onChange={(c) => (setChip(c), setAt(0))} options={[...chips, ...lists.filter((l) => l === chip)].map((c) => ({ value: c, label: c }))} />
        {text && (
          <>
            <ModeBoxes modes={modes} onModes={setModes} />
            <MaskField class="input command-mask" mask={mask} onMask={setMask} />
            {!app.readOnly && (
              <Button small variant="link" onClick={() => (close(), app.open({ kind: "replace", query, caseSensitive, wholeWord, regex }))}>
                Replace...
              </Button>
            )}
          </>
        )}
      </div>
      {text && <p class="muted command-scope">{scopeText(app.project, checkout, sessions, app.state.repos)}</p>}
      {/* The options are read one at a time: how many there are, or why there are none, is said here. */}
      <Announce text={note ?? `${found ?? plural(list.length, "result")}.`} />
      {note && <Placeholder>{note}</Placeholder>}
      {found && (!note || searching === "running") && <p class="muted command-count">{searching === "running" ? `${found} so far` : found}</p>}
      {names.error && (chip === "Files" || chip === "Everything") && query && <Placeholder>File names are not available: {errorText(names.error, app.machine)}</Placeholder>}
      <div class="command-results" role="listbox" id={ids + "-results"}>
        {list.map((row, i) => [
          row.at && row.at.path !== list[i - 1]?.at?.path && (
            <div class="command-file" role="presentation" key={"file:" + row.at.path}>
              <span class="ellipsis">{visible(row.at.path)}</span>
              <span class="muted">{plural(perFile.get(row.at.path) ?? 0, "match", "matches")}</span>
            </div>
          ),
          <button
            key={row.kind + row.label + row.detail + (row.at ? `${row.at.path}:${row.at.line}` : "")}
            id={`${ids}-${i}`}
            type="button"
            role="option"
            tabIndex={-1}
            aria-selected={i === selected}
            aria-disabled={row.off ? true : undefined}
            class={"command-row" + (i === selected ? " is-selected" : "") + (row.off ? " is-off" : "") + (row.at ? " is-under" : "")}
            aria-label={row.at ? `${row.label}, ${visible(row.at.path)} line ${row.at.line}` : undefined}
            onClick={() => choose(row)}
          >
            <span class="muted">{row.at ? `Line ${row.at.line}` : row.kind}</span>
            <RowLabel row={row} />
            <span class="muted ellipsis">{row.off ?? row.detail}</span>
          </button>,
        ])}
      </div>
    </>
  );
  if (docked)
    return (
      <section class="command command-docked" aria-label="Search" onKeyDown={onKeyDown} ref={box}>
        <ToolHeader title="Search" />
        {body}
      </section>
    );
  return (
    <div class="scrim command-scrim" onMouseDown={(e) => e.target === e.currentTarget && close()}>
      <div class="command" role="dialog" aria-modal="true" aria-label="Search" onKeyDown={onKeyDown} ref={box}>
        {body}
        <FindInTerminal focus={command?.find === true} />
      </div>
    </div>
  );
}
