// Settings as plain values: the defaults the window draws with before the host
// has answered, and the shortcuts with what may replace them.
import type { Desktop, RelayAccount, RemoteState, Session, Settings, UpdateStatus } from "../../../proto/ts/proto.ts";
import { plural, sentence, versionName, visible } from "../app/text.ts";
import type { Transport } from "../net/transport.ts";

export const defaults: Settings = {
  accent: "#5b83ff",
  shortcuts: {},
  macShortcuts: {},
  updateCheck: true,
  terminal: { fontSize: 12.5, scrollback: 10000, cursor: "block", cursorBlink: true },
  history: { keepDays: 30, maxMB: 256 },
  editor: { foldGutter: true, inlayHints: false, stickyLines: true },
  todo: ["TODO", "FIXME", "HACK", "XXX"],
  debug: { jsDebug: "" },
  memoryAsk: true,
};

export const accents = [
  { value: "#5b83ff", name: "Blue" },
  { value: "#b18cff", name: "Violet" },
  { value: "#56c2a8", name: "Teal" },
];

export type Shortcut =
  | "commandBox" | "goToSymbol" | "files" | "sessions" | "changes" | "worktrees" | "team" | "structure"
  | "dock" | "problems" | "waitingNext" | "waitingPrev" | "sessionNext" | "sessionPrev" | "save" | "findInFiles" | "replace" | "rerun" | "runToCursor" | "evaluate"
  | "back" | "forward" | "recentFiles" | "recentLocations" | "toggleBookmark" | "mnemonicBookmark" | "bookmarks" | "settings" | "selectInFiles" | "splitRight";

export type Bindings = Partial<Record<Shortcut, string>>;

/** Whether the window runs on a Mac, where Mod is Cmd and Option types characters. */
export const onMac = () => typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform);

/**
 * terminal: the action also works while a terminal has the focus.
 * mac: the default on a Mac where keys differs. Option with a key types a
 * character there (Option+- is an en dash, Option+J a delta), so no Mac
 * default uses Option alone. A terminal gets Ctrl as control characters and
 * never gets Cmd, so the ones that work from a terminal use Cmd, with Option
 * where Cmd alone is the browser's. Cmd+Option with a digit, [ or ] is free
 * in Chrome, Firefox and macOS.
 */
export const shortcutList: { id: Shortcut; label: string; keys: string; mac?: string; terminal: boolean }[] = [
  { id: "commandBox", label: "Search", keys: "Mod+KeyP", terminal: false },
  // Ctrl+Alt+Shift+N in JetBrains IDEs, but Ctrl+Alt is AltGr on Windows.
  // Cmd+Option+O on a Mac, as there.
  { id: "goToSymbol", label: "Go to symbol", keys: "Alt+Shift+KeyN", mac: "Mod+Alt+KeyO", terminal: false },
  { id: "files", label: "Files", keys: "Alt+Digit1", mac: "Mod+Alt+Digit1", terminal: true },
  { id: "sessions", label: "Sessions", keys: "Alt+Digit2", mac: "Mod+Alt+Digit2", terminal: true },
  { id: "changes", label: "Changes", keys: "Alt+Digit3", mac: "Mod+Alt+Digit3", terminal: true },
  { id: "worktrees", label: "Worktrees", keys: "Alt+Digit4", mac: "Mod+Alt+Digit4", terminal: true },
  { id: "team", label: "Team", keys: "Alt+Digit5", mac: "Mod+Alt+Digit5", terminal: true },
  // Cmd+7 picks the seventh tab in Chrome, so Cmd+Shift+7, which neither
  // Chrome, Firefox nor macOS uses.
  { id: "structure", label: "Structure", keys: "Alt+Digit7", mac: "Mod+Shift+Digit7", terminal: true },
  { id: "problems", label: "Problems", keys: "Alt+Digit6", mac: "Mod+Alt+Digit6", terminal: true },
  { id: "dock", label: "Show or hide terminal", keys: "Alt+Digit0", mac: "Mod+Alt+Digit0", terminal: true },
  // Cmd+Option+J and K open the browsers' consoles.
  { id: "waitingNext", label: "Next session that needs you", keys: "Alt+KeyJ", mac: "Mod+Alt+BracketRight", terminal: true },
  { id: "waitingPrev", label: "Previous session that needs you", keys: "Alt+KeyK", mac: "Mod+Alt+BracketLeft", terminal: true },
  // The same keys with Shift go through every session, in the Sessions
  // list's order. Cmd+Option+Shift+] is the browser's, so a Mac has the two
  // free Cmd+Option digits.
  { id: "sessionNext", label: "Next session", keys: "Alt+Shift+KeyJ", mac: "Mod+Alt+Digit9", terminal: true },
  { id: "sessionPrev", label: "Previous session", keys: "Alt+Shift+KeyK", mac: "Mod+Alt+Digit8", terminal: true },
  { id: "save", label: "Save", keys: "Mod+KeyS", terminal: false },
  { id: "findInFiles", label: "Find in files", keys: "Mod+Shift+KeyF", terminal: false },
  { id: "replace", label: "Replace in files", keys: "Mod+Shift+KeyH", terminal: false },
  { id: "rerun", label: "Run the last configuration again", keys: "Alt+F10", mac: "Mod+F10", terminal: true },
  // The JetBrains keys. Alt+F8 resizes the window on some Linux desktops,
  // where it can be moved in Settings. A Mac default is never Option alone,
  // and Cmd+F8 sets a breakpoint, so evaluate is Cmd+Option+F8 there.
  { id: "runToCursor", label: "Run to cursor", keys: "Alt+F9", mac: "Mod+F9", terminal: false },
  { id: "evaluate", label: "Evaluate expression", keys: "Alt+F8", mac: "Mod+Alt+F8", terminal: false },
  // Cmd+[ and Cmd+] are Back and Forward in JetBrains IDEs, and in the
  // browser's menu, which a page that handles them first keeps them from.
  { id: "back", label: "Back", keys: "Alt+Minus", mac: "Mod+BracketLeft", terminal: false },
  { id: "forward", label: "Forward", keys: "Alt+Equal", mac: "Mod+BracketRight", terminal: false },
  { id: "recentFiles", label: "Recent files", keys: "Mod+KeyE", terminal: false },
  { id: "recentLocations", label: "Recent locations", keys: "Mod+Shift+KeyE", terminal: false },
  { id: "toggleBookmark", label: "Bookmark the line", keys: "Mod+F2", terminal: false },
  // Ctrl+F11, the JetBrains key, is the browser's full screen with Ctrl.
  { id: "mnemonicBookmark", label: "Bookmark the line with a mnemonic", keys: "Alt+Shift+F2", mac: "Mod+Alt+F2", terminal: false },
  { id: "bookmarks", label: "Bookmarks", keys: "Mod+Shift+F2", terminal: false },
  // Cmd+, as every Mac app has it. JetBrains' Ctrl+Alt+S is AltGr+S on
  // Windows, which types a character, so Ctrl+, there, which no browser binds.
  { id: "settings", label: "Settings", keys: "Mod+Comma", terminal: false },
  // Alt+F1 opens Select In in JetBrains IDEs. A Mac default is never Option
  // alone, so Cmd+Option+F1 there, which neither browser nor macOS binds.
  { id: "selectInFiles", label: "Select in Files", keys: "Alt+F1", mac: "Mod+Alt+F1", terminal: false },
  // Ctrl+\ and Cmd+\, as in other editors; no browser binds them.
  { id: "splitRight", label: "Split right", keys: "Mod+Backslash", terminal: false },
];

/**
 * The shortcuts changed on this platform. A Mac keeps its own, since its keys
 * differ: a combo that suits one platform may not work on the other.
 */
export const changedOn = (s: Pick<Settings, "shortcuts" | "macShortcuts">, mac = onMac()): Bindings => (mac ? s.macShortcuts : s.shortcuts) as Bindings;

/** The settings patch that makes changed this platform's shortcuts. */
export const shortcutsPatch = (changed: Record<string, string>, mac = onMac()) => (mac ? { macShortcuts: changed } : { shortcuts: changed });

/** The combo an action has when nothing changed it. */
export function defaultOf(id: Shortcut, mac = onMac()): string {
  const s = shortcutList.find((x) => x.id === id)!;
  return (mac && s.mac) || s.keys;
}

/**
 * The combo of an action. A changed one the browser, terminals or Save keep
 * on this platform, as settings written elsewhere may hold, is passed over
 * for the default.
 */
export function bindingOf(id: Shortcut, changed: Bindings, mac = onMac()): string {
  const combo = changed[id];
  return combo && !refused(id, combo, undefined, mac) ? combo : defaultOf(id, mac);
}

interface Pressed {
  code: string;
  altKey: boolean;
  ctrlKey: boolean;
  metaKey: boolean;
  shiftKey: boolean;
}

/**
 * The combo a key press is, by its code so that macOS Option does not turn a
 * letter into a symbol: Ctrl (on a Mac), Mod, Alt and Shift in that order,
 * then the code. Undefined with the Windows key held, which no combo uses.
 */
export function pressedCombo(e: Pressed, mac: boolean): string | undefined {
  const mod = mac ? e.metaKey : e.ctrlKey;
  if (!mac && e.metaKey) return undefined;
  return (mac && e.ctrlKey ? "Ctrl+" : "") + (mod ? "Mod+" : "") + (e.altKey ? "Alt+" : "") + (e.shiftKey ? "Shift+" : "") + e.code;
}

/**
 * The combo a key press is, or undefined for a press that cannot be a
 * shortcut: one needs Mod or Alt, and both only on a Mac, since Ctrl+Alt is
 * AltGr on Windows. Ctrl on a Mac is the editor's own keys' alone.
 */
export function comboOf(e: Pressed, mac: boolean): string | undefined {
  if (!/^(Key[A-Z]|Digit\d|F([1-9]|1[0-2])|Minus|Equal|BracketLeft|BracketRight|Comma|Backslash)$/.test(e.code)) return undefined;
  const mod = mac ? e.metaKey : e.ctrlKey;
  if (!mod && !e.altKey) return undefined;
  if (mod && e.altKey && !mac) return undefined;
  if (mac && e.ctrlKey) return undefined;
  return pressedCombo(e, mac);
}

const symbols: Record<string, string> = { Backslash: "\\", Minus: "-", Equal: "=", Slash: "/", Comma: ",", BracketLeft: "[", BracketRight: "]", Period: ".", ArrowUp: "Up", ArrowDown: "Down", ArrowLeft: "Left", ArrowRight: "Right" };

export function comboLabel(combo: string, mac: boolean): string {
  const parts = combo.split("+").map((p) => (p === "Mod" ? (mac ? "Cmd" : "Ctrl") : (symbols[p] ?? p.replace(/^(Key|Digit)/, ""))));
  // Ctrl and Cmd read with a space, as the toolbar writes them.
  return parts.join(parts[0] === "Alt" || parts.length > 2 || /^\W$/.test(parts.at(-1)!) ? "+" : " ");
}

/**
 * The code editor's own keys. While an editor has the focus they are the
 * editor's, also where the app gives the same key to an action. The
 * occurrence keys are Alt+G, Alt+Shift+G and Ctrl+Alt+Shift+G, so Alt+J and
 * Alt+Shift+J stay Next session that needs you and Next session.
 */
export type EditorKey =
  | "nextOccurrence" | "dropOccurrence" | "allOccurrences" | "fold" | "unfold" | "foldAll" | "unfoldAll" | "format" | "organizeImports"
  | "definition" | "usages" | "rename" | "quickFix" | "signatureHelp"
  | "implementation" | "typeDefinition" | "callHierarchy" | "typeHierarchy" | "quickDoc"
  | "duplicate" | "moveLineUp" | "moveLineDown" | "extendSelection" | "shrinkSelection"
  | "toggleBreakpoint" | "editBreakpoint" | "nextConflict" | "previousConflict" | "runTest" | "debugTest" | "nextProblem" | "previousProblem"
  | "comment" | "blockComment" | "joinLines" | "toggleCase" | "pasteFromHistory" | "refactorThis" | "surroundWith";

/** also: other combos that do the same, not shown. */
// mac: the keys on a Mac, where Option+J types a delta: Ctrl+G and its
// kin, as in JetBrains IDEs there.
export const editorKeyList: { id: EditorKey; label: string; keys: string; mac?: string; also?: string[] }[] = [
  // Alt+J, the JetBrains key, is Next session that needs you and Alt+Shift+J
  // Next session, which a file would otherwise take from the window. Alt+G
  // is free in both browsers, and is G as on a Mac.
  { id: "nextOccurrence", label: "Add the next occurrence to the selection", keys: "Alt+KeyG", mac: "Ctrl+KeyG" },
  { id: "dropOccurrence", label: "Take the last occurrence out of the selection", keys: "Alt+Shift+KeyG", mac: "Ctrl+Shift+KeyG" },
  { id: "allOccurrences", label: "Select every occurrence", keys: "Mod+Alt+Shift+KeyG", mac: "Ctrl+Mod+KeyG" },
  { id: "fold", label: "Fold the block at the caret", keys: "Mod+Minus", also: ["Mod+NumpadSubtract"] },
  { id: "unfold", label: "Unfold the block at the caret", keys: "Mod+Equal", also: ["Mod+NumpadAdd"] },
  { id: "foldAll", label: "Fold every block", keys: "Mod+Shift+Minus", also: ["Mod+Shift+NumpadSubtract"] },
  { id: "unfoldAll", label: "Unfold every block", keys: "Mod+Shift+Equal", also: ["Mod+Shift+NumpadAdd"] },
  // Cmd+Option+L on a Mac is Chrome's Downloads and Ctrl+Option is
  // VoiceOver's, so Ctrl+Shift+L, which no browser or macOS binds.
  { id: "format", label: "Reformat the selection, or the file", keys: "Mod+Alt+KeyL", mac: "Ctrl+Shift+KeyL" },
  // Ctrl+Alt+O as in JetBrains IDEs; on a Mac Ctrl+Option is VoiceOver's.
  { id: "organizeImports", label: "Optimize imports", keys: "Mod+Alt+KeyO", mac: "Ctrl+Shift+KeyO" },
  { id: "definition", label: "Go to definition", keys: "Mod+KeyB" },
  { id: "usages", label: "Find usages", keys: "Alt+F7" },
  // The JetBrains keys with Ctrl+Alt, which AltGr is not: the editor lets
  // AltGr type. On a Mac Cmd+Option+B is Chrome's, so Ctrl+Shift there.
  { id: "implementation", label: "Go to implementations", keys: "Mod+Alt+KeyB", mac: "Ctrl+Shift+KeyI" },
  // Ctrl+Shift+B, the JetBrains key, shows Chrome's bookmarks bar.
  { id: "typeDefinition", label: "Go to type definition", keys: "Mod+Alt+Shift+KeyB", mac: "Ctrl+Shift+KeyB" },
  { id: "callHierarchy", label: "Call hierarchy", keys: "Mod+Alt+KeyH", mac: "Ctrl+Shift+KeyH" },
  // Ctrl+H, the JetBrains key, is the browser's history, and on a Mac the
  // editor's Backspace.
  { id: "typeHierarchy", label: "Type hierarchy", keys: "Mod+Alt+Shift+KeyH", mac: "Ctrl+Shift+KeyT" },
  // Ctrl+Q, the JetBrains key, quits Firefox on Linux. Ctrl+J on a Mac, as there.
  { id: "quickDoc", label: "Quick documentation", keys: "Mod+Alt+KeyQ", mac: "Ctrl+KeyJ" },
  { id: "rename", label: "Rename the symbol at the caret", keys: "Shift+F6" },
  // Option+Enter, as in JetBrains IDEs, also works on a Mac. Option alone
  // types a character there, so the Mac default is not Option+Enter, and
  // Cmd+. is Stop in Chrome's Mac menu (and the system's cancel key), so it
  // is Ctrl+Enter, which no browser binds.
  { id: "quickFix", label: "Quick fixes and refactorings", keys: "Alt+Enter", mac: "Ctrl+Enter", also: ["Alt+Enter"] },
  // Ctrl+T on a Mac, as in JetBrains IDEs there; no browser binds it.
  { id: "refactorThis", label: "Refactor this: the language server's refactorings here", keys: "Mod+Alt+Shift+KeyT", mac: "Ctrl+KeyT" },
  // Ctrl+Alt+T, the JetBrains key, is AltGr+T on Windows, which types a
  // character; Cmd+Option+T as in JetBrains IDEs on a Mac, which no browser binds.
  { id: "surroundWith", label: "Surround with: if, for, try, a block, brackets or quotes", keys: "Alt+Shift+KeyT", mac: "Mod+Alt+KeyT" },
  // Ctrl+P, the JetBrains key, is Search here.
  { id: "signatureHelp", label: "Show the parameters of the call", keys: "Mod+Shift+Space" },
  { id: "duplicate", label: "Duplicate the selection, or the line", keys: "Mod+KeyD" },
  { id: "moveLineUp", label: "Move the line up", keys: "Alt+Shift+ArrowUp" },
  { id: "moveLineDown", label: "Move the line down", keys: "Alt+Shift+ArrowDown" },
  { id: "comment", label: "Comment or uncomment the lines", keys: "Mod+Slash" },
  // Cmd+Shift+/ is the Help menu's search on a Mac, so Cmd+Option+/ as in
  // JetBrains IDEs there.
  { id: "blockComment", label: "Comment or uncomment the selection with a block comment", keys: "Mod+Shift+Slash", mac: "Mod+Alt+Slash" },
  // Ctrl+Shift+J, the browsers' console, is a menu key the editor can take.
  { id: "joinLines", label: "Join lines", keys: "Mod+Shift+KeyJ", mac: "Ctrl+Shift+KeyJ" },
  { id: "toggleCase", label: "Toggle case", keys: "Mod+Shift+KeyU" },
  // Paste as plain text in the browsers' Edit menus, which a page can take.
  { id: "pasteFromHistory", label: "Paste from history", keys: "Mod+Shift+KeyV" },
  // Ctrl+W, the JetBrains key, closes a browser tab before the page sees it,
  // so it works only where the page has its own window. Alt+Shift+Right and
  // Left work everywhere. On a Mac, Option+Up and Down as in JetBrains IDEs.
  { id: "extendSelection", label: "Extend the selection", keys: "Alt+Shift+ArrowRight", mac: "Alt+ArrowUp", also: ["Mod+KeyW"] },
  { id: "shrinkSelection", label: "Shrink the selection", keys: "Alt+Shift+ArrowLeft", mac: "Alt+ArrowDown", also: ["Mod+Shift+KeyW"] },
  { id: "toggleBreakpoint", label: "Set or clear a breakpoint on the line", keys: "Mod+F8" },
  { id: "editBreakpoint", label: "Edit the line's breakpoint: condition, hit count or log message", keys: "Mod+Shift+F8" },
  // F7, the JetBrains key, steps into while a program is stopped, from
  // anywhere in the window; with Ctrl (Cmd on a Mac) the debugger lets it by.
  { id: "nextConflict", label: "Next merge conflict", keys: "Mod+F7" },
  { id: "previousConflict", label: "Previous merge conflict", keys: "Mod+Shift+F7" },
  // The JetBrains keys for the test at the caret. Ctrl, not Cmd, on a Mac,
  // as there: Cmd+Shift+R reloads the page and Cmd+Shift+D bookmarks tabs.
  // F2 and Shift+F2 as in JetBrains editors; F2 renames in the file tree,
  // which has its own focus.
  { id: "nextProblem", label: "Next problem in the file", keys: "F2" },
  { id: "previousProblem", label: "Previous problem in the file", keys: "Shift+F2" },
  { id: "runTest", label: "Run the test the caret is in", keys: "Mod+Shift+F10", mac: "Ctrl+Shift+KeyR" },
  { id: "debugTest", label: "Debug the test the caret is in", keys: "Mod+Shift+F9", mac: "Ctrl+Shift+KeyD" },
];

/** The keys of one of the editor's own actions, on this platform. */
export const editorKeyOf = (k: (typeof editorKeyList)[number], mac = onMac()) => (mac && k.mac) || k.keys;

export const editorKey = (id: EditorKey, mac = onMac()) => editorKeyOf(editorKeyList.find((k) => k.id === id)!, mac);

/*
 * The combos the browser or the system keeps, or that a page cannot rely on
 * getting first. From the browsers' sources (Chromium's
 * browser_command_controller.cc, global_keyboard_shortcuts_mac.mm and
 * accelerators_cocoa.mm; Firefox's browser-sets.inc), read December 2026:
 *
 * - A page gets a key before the browser's own use of it, unless the browser
 *   reserves it, and preventDefault then keeps it from the browser. Firefox
 *   reserves only new and close tab or window, a private window, quit and
 *   leaving full screen. Chromium reserves no key at all in an installed
 *   app's window. In a tab it reserves what its IsReservedCommand lists,
 *   which was not found in the files read; it is known as new, close and
 *   reopen tab or window, next and previous tab, and quit. Ctrl+E and Cmd+E
 *   (the search in the address bar, where bound) and Cmd+[ and Cmd+] (Back
 *   and Forward in Chrome's Mac menu) are menu keys a page can take. Check
 *   that list again before giving a default a key the browser binds.
 * - Chrome on a Mac picks a tab with Cmd+1 to Cmd+9 and Cmd+Shift+[ or ],
 *   outside its menu; macOS takes Cmd+Shift+3 to Cmd+Shift+6 for screenshots.
 *   Windows may switch the keyboard layout with Ctrl+Shift and a digit.
 * - Ctrl or Cmd with - and = zoom the page.
 * - Cmd+Option, on a Mac only: Chrome has I, J, C (developer tools), B, U,
 *   P, N, F, L and R, Firefox F, R, U and Shift+] and, for its developer
 *   tools, I, K, C, E, M and S, and macOS D, H and M. Digits, [ and ] are
 *   free, and so is O.
 * - Ctrl on a Mac is free in both browsers' Mac tables but for Firefox's
 *   Ctrl+Z, X and M, and Ctrl+Option is VoiceOver's, so the editor's own Mac
 *   keys use Ctrl or Ctrl+Shift: Reformat is Ctrl+Shift+L, since
 *   Cmd+Option+L shows Chrome's downloads.
 * - Ctrl+F and Cmd+F find in the page. With Shift they are at most menu
 *   keys, which a page can take, so Find in files has them, as in JetBrains
 *   IDEs.
 * - Cmd+. is Stop in Chrome's Mac menu (IDC_STOP in accelerators_cocoa.mm)
 *   and cancels in macOS dialogs. Firefox's table was not read again for it.
 * - Safari's source was not read; the rules hold it to the same list.
 *
 * This list holds the window's shortcuts, which act from anywhere. The
 * editor's own keys act only in a focused editor and are not held to it:
 * fold and unfold (Ctrl with - and =), Duplicate (Ctrl+D) and Join lines
 * take keys the browser would otherwise have, as in JetBrains IDEs.
 */
const browser =
  /^Mod\+Alt\+(Shift\+)?Key[ABCDEFHIJKLMNPRSUZ]$|^Mod\+Alt\+Shift\+Bracket(Left|Right)$|^Mod\+(Shift\+)?(Key[WTNQRLDJ]|Minus|Equal)$|^Mod\+KeyF$|^Mod\+Digit\d$|^Mod\+Shift\+Digit[0-6]$|^Mod\+Shift\+Bracket(Left|Right)$|^Mod\+KeyH$|^Mod\+Shift\+Key[ICOBP]$|^Mod\+Key[CVXZYAGO]$|^Mod\+Period$|^Alt\+F4$|^(Mod|Alt)\+(Shift\+)?F(5|11|12)$/;
// What readline, shells and the CLI use.
const shell = /^Alt\+(Shift\+)?Key[BFD]$/;

/**
 * Why this combo cannot be that action's, if it cannot. With the changed
 * bindings, also when the action that has it could not take this one's in a swap.
 */
export function refused(id: Shortcut, combo: string, changed?: Bindings, mac = onMac()): string | undefined {
  if (!mac && combo.startsWith("Mod+Alt+")) return "Ctrl+Alt is AltGr on Windows, which types characters.";
  if (combo.endsWith("+Comma") && combo !== "Mod+Comma") return mac ? "A comma goes with Cmd alone." : "A comma goes with Ctrl alone.";
  if (combo.endsWith("+Backslash") && combo !== "Mod+Backslash") return mac ? "A backslash goes with Cmd alone." : "A backslash goes with Ctrl alone.";
  if (browser.test(combo)) return "The browser uses that one.";
  if (shell.test(combo)) return "Terminals use that one.";
  const action = shortcutList.find((s) => s.id === id)!;
  // A terminal gets Ctrl combos, and on a Mac never Cmd ones.
  if (action.terminal && !combo.startsWith("Alt+") && !(mac && combo.startsWith("Mod+"))) {
    return mac ? "This one works from a terminal, so it needs Option or Cmd." : "This one works from a terminal, so it needs Alt.";
  }
  if (combo === "Mod+KeyS" && id !== "save") return "Save uses that one.";
  // Inside a file the editor's key comes first, so the shortcut would do
  // nothing there. No default shares one.
  const editor = combo !== defaultOf(id, mac) && editorKeyList.find((k) => editorKeyOf(k, mac) === combo);
  if (editor) return `${editor.label}, in the editor, uses that one.`;
  const other = changed && clash(id, combo, changed, mac);
  if (other && refused(other.id, bindingOf(id, changed, mac), undefined, mac)) return `${other.label} uses that one, and cannot take ${action.label}'s keys in a swap.`;
  return undefined;
}

/** The other action this combo already belongs to. */
export const clash = (id: Shortcut, combo: string, changed: Bindings, mac = onMac()) =>
  shortcutList.find((s) => s.id !== id && bindingOf(s.id, changed, mac) === combo);

/**
 * The changed bindings after giving an action a combo. An action that had it
 * takes the one this action had.
 */
export function rebind(changed: Bindings, id: Shortcut, combo: string, mac = onMac()): Record<string, string> {
  const next: Record<string, string> = { ...(changed as Record<string, string>) };
  const other = clash(id, combo, changed, mac);
  const had = bindingOf(id, changed, mac);
  next[id] = combo;
  if (other) next[other.id] = had;
  for (const s of shortcutList) if (next[s.id] === defaultOf(s.id, mac)) delete next[s.id];
  return next;
}

/** The rows of the account section. */
export function accountRows(s: RemoteState): [string, string][] {
  const a = s.account;
  if (!a) return [];
  return [
    ["Account", a.email || "No email address"],
    ["Plan", a.plan || (a.subscribed ? "Subscribed" : "No plan")],
  ];
}

/** What the person types to delete the account. The host checks it too. */
export const confirmDelete = "delete";

/** Why the account cannot be deleted from here, if it cannot. Only a desktop
 * on the account may delete it, so a lost or stolen device cannot. */
export function deleteReason(a: RelayAccount, local: boolean): string | undefined {
  if (!local) return "Delete the account from a desktop on the account";
  if (a.subscribed) return "Cancel the subscription from Billing first";
  return undefined;
}

/** What deleting the relay account removes, for its confirmation. */
export function deleteAccountText(a: RelayAccount, machine: string): string[] {
  const whose = a.email ? `The relay account for ${visible(a.email)}` : "The relay account";
  return [
    `${whose} is deleted, with its ${plural(a.desktops, "desktop")}, ${machine} included.`,
    "Remote access turns off on each of them, and no device can reach them through the relay until they join an account again. Paired devices are kept.",
    "This cannot be undone.",
  ];
}

const sessions = (n: number) => (n === 1 ? "1 session is" : `${n} sessions are`);

export function versionLine(s: UpdateStatus): string {
  const current = versionName(s.current);
  if (s.staged && s.staged !== s.current) return `${current}, ${versionName(s.staged)} installs at the next restart`;
  if (s.available && s.latest) return `${current}, ${versionName(s.latest)} available`;
  if (!s.checkedAt) return current;
  return s.latest ? `${current}, latest` : `${current}, no releases yet`;
}

/** What a restart would stop, counted from the live session list. */
type Busy = { open: number; working: number; waiting: number };

export function busyCounts(list: readonly Pick<Session, "state">[]): Busy {
  const count = (...states: Session["state"][]) => list.filter((s) => states.includes(s.state)).length;
  return { open: list.length - count("exited"), working: count("working", "starting"), waiting: count("waiting") };
}

/** The restart dialog's title. It names Flockdeck, so it does not read as restarting the computer. */
export const restartTitle = (machine: string, version?: string) =>
  version ? `Update Flockdeck on ${machine} to ${versionName(version)} and restart?` : `Restart Flockdeck on ${machine}?`;

export const restartText = (b: Busy): string => busyText(b, "Open sessions start again once Flockdeck is back.");

/** The quit dialog's words: what is lost, and that the sessions come back. */
export const quitText = (b: Busy): string => busyText(b, "The sessions running now start again the next time Flockdeck starts.");

function busyText(b: Busy, after: string): string {
  if (b.open === 0) return "No session is open.";
  const busy = b.working + b.waiting;
  if (busy === 0) return `No session is busy. ${after}`;
  const parts = [];
  if (b.working > 0) parts.push(`${sessions(b.working)} working`);
  if (b.waiting > 0) parts.push(b.working > 0 ? `${b.waiting} ${b.waiting === 1 ? "is" : "are"} waiting on you` : `${sessions(b.waiting)} waiting on you`);
  return `${parts.join(" and ")}. ${busy === 1 ? "Its current turn" : "Their current turns"} will be lost. ${after}`;
}

/** A new tab, as far as Billing uses one. */
interface BillingTab {
  opener: unknown;
  location: { replace(url: string): void };
  close(): void;
}

/** What Billing needs of the browser the page is in. */
interface BillingBrowser {
  /** A blank tab, or null where none can be opened. */
  tab(): BillingTab | null;
}

/**
 * Billing's tabs, opened by win. The tab is opened without noopener, since
 * that gives back no tab to send on. The remote client's
 * Cross-Origin-Opener-Policy is same-origin-allow-popups so that this tab
 * still reaches the billing service.
 */
export const billingTabs = (win: { open(url: string, target: string): BillingTab | null }): BillingBrowser => ({ tab: () => win.open("", "_blank") });

/** Said when the relay has no billing link to give. */
export const billingElsewhere = "Billing is not available on this Flockdeck Remote service.";

/**
 * The Billing button. The host asks the relay for a link that signs this
 * account in to its subscribe or billing page, a new one each time.
 *
 * At the host's own computer the host opens it in the system browser, since
 * the desktop window cannot, and the page never has the link. Elsewhere the
 * tab is opened before asking, while the click still counts, or a browser
 * blocks it as a pop-up; its opener is cut before it goes anywhere.
 *
 * The answer is what to tell the user, if anything.
 */
export async function openBilling(host: Pick<Transport, "call">, local: boolean, browser: BillingBrowser): Promise<string | undefined> {
  const tab = local ? null : browser.tab();
  if (!local && !tab) throw new Error("No new tab could be opened. Allow pop-ups for this page, then try again.");
  if (tab) tab.opener = null;
  try {
    const link = await host.call("remote.billingLink", { open: local });
    if (!tab) return "Billing opened in your browser.";
    tab.location.replace(link.url!);
    return undefined;
  } catch (e) {
    tab?.close();
    if ((e as { code?: string }).code === "not_found") return billingElsewhere;
    throw e;
  }
}

/**
 * The "Join code for another computer". The host asks the relay for a code
 * once this computer is on an account. A code from another computer is
 * entered here only while remote access is off on this machine: turning it on
 * is when the host registers, and a host that has registered does not use one.
 * A code is made only at a computer on the account, not from a device.
 */
export function joinCode(s: RemoteState): { reason?: string; enter: boolean } {
  const enter = s.local && !s.enabled;
  if (!s.enabled) return { reason: "Turn remote access on first", enter };
  if (!s.account) return { reason: s.accountError ? "The relay did not answer" : "Not registered with the relay yet", enter };
  if (!s.local) return { reason: "Make a join code on a desktop on the account", enter };
  return { enter };
}

/** The command that puts another desktop on the account with code. */
export const joinCommand = (code: string) => `FLOCKDECK_REMOTE_JOIN=${code} flockdeck remote enable`;

/** A desktop's state, as its row shows it. */
export function desktopState(d: Desktop): string {
  if (d.online) return "Online";
  return d.lastSeen ? `Last seen ${new Date(d.lastSeen).toLocaleString()}` : "Not seen yet";
}


export const updateFailedText = (error: string) => `${sentence(error)} Nothing was changed.`;
