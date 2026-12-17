// Editor groups and their tabs, as plain values, and the window widths they
// fit. The moves between layouts are in tabMoves.ts.
import type { PaneId } from "../dock/model.ts";
import type { LSPLocation } from "../../../proto/ts/proto.ts";

export type Tab =
  | { kind: "file"; path: string; checkout: string; line?: number; col?: number }
  | { kind: "session"; sessionId: string }
  | { kind: "sessionInfo"; sessionId: string }
  | { kind: "branchSummary"; sessionId: string }
  /** An earlier conversation, read only; title names the tab until it loads. find: the words of a search, whose first message it opens on. */
  | { kind: "conversation"; projectId: string; conversationId: string; title?: string; find?: string }
  | { kind: "newSession"; checkout?: string }
  | { kind: "projects" }
  | { kind: "signin" }
  | { kind: "signinHelp" }
  | { kind: "whatsNew" }
  | { kind: "trees" }
  | { kind: "team" }
  | { kind: "runs" }
  | { kind: "review"; checkout: string }
  | { kind: "merge"; checkout: string }
  | { kind: "settings" }
  | { kind: "log" }
  /** With commit, what that commit changed in the file. */
  | { kind: "diff"; path: string; checkout: string; commit?: string }
  /** The commits of a checkout, of a branch, or of one path, a file's or, with folder, a folder's. */
  | { kind: "gitLog"; checkout: string; ref?: string; path?: string; folder?: boolean }
  | { kind: "commit"; checkout: string; commit: string }
  | { kind: "stashes"; checkout: string }
  | { kind: "compare"; path: string; checkout: string }
  /**
   * The file at a branch or commit beside the working copy. No ref until one
   * is picked. With topAt, a file outside the checkout, by its path from the
   * top of the repository, beside itself at commit topAt: its working copy is
   * not read.
   */
  | { kind: "compareRef"; path: string; checkout: string; ref?: string; topAt?: string }
  | { kind: "fileAt"; path: string; checkout: string; ref: string }
  /** A file outside the project that a language server pointed to, by its absolute path, read only. */
  | { kind: "external"; path: string; line?: number; col?: number }
  /** The files of the working tree that differ from a branch or commit. No ref until one is picked. */
  | { kind: "compareTree"; checkout: string; ref?: string }
  /** The files that differ between two commits, from the older, from, to the newer, ref. */
  | { kind: "compareCommits"; checkout: string; from: string; ref: string }
  /** The commits each of two branches has that the other does not. No branch until one is picked. */
  | { kind: "compareBranches"; checkout: string; a?: string; b?: string }
  /** Two files of a checkout, or with "" the file beside the clipboard's text. */
  | { kind: "compareFiles"; path: string; checkout: string; with: string }
  /** How the folder with differs from the folder at path. */
  | { kind: "compareFolders"; path: string; checkout: string; with: string }
  /** The commits that changed lines start to end of a file, as last committed. */
  | { kind: "lineHistory"; path: string; checkout: string; start: number; end: number }
  | { kind: "conflict"; path: string; checkout: string }
  | { kind: "history"; path: string; checkout: string }
  | { kind: "folderHistory"; path: string; checkout: string }
  /** A pane moved into the editor. */
  | { kind: "pane"; pane: PaneId }
  /** The search it was opened with, if any. */
  | { kind: "replace"; query?: string; caseSensitive?: boolean; wholeWord?: boolean; regex?: boolean };

export interface Group {
  tabs: Tab[];
  active: number;
  /** The ids of the tabs pinned, which come first and which Close others and Close all keep. */
  pinned?: string[];
}

export interface Layout {
  groups: Group[];
  focused: number;
  /** Relative widths of the groups. */
  ratios: number[];
}


export const emptyLayout = (): Layout => ({ groups: [{ tabs: [], active: 0 }], focused: 0, ratios: [1] });

// not shown: a tab's id
export function tabId(t: Tab): string {
  switch (t.kind) {
    case "diff":
      return `${t.kind}:${t.checkout}:${t.path}` + (t.commit ? `@${t.commit}` : "");
    case "compareRef":
      return `${t.kind}:${t.checkout}:${t.path}` + (t.topAt ? `@top:${t.topAt}` : "");
    case "file":
    case "compare":
    case "conflict":
    case "history":
    case "folderHistory":
      return `${t.kind}:${t.checkout}:${t.path}`;
    case "gitLog":
      return `${t.kind}:${t.checkout}:${t.ref ?? ""}:${t.path ?? ""}`;
    case "commit":
      return `${t.kind}:${t.checkout}:${t.commit}`;
    case "compareTree":
    case "compareBranches":
      return `${t.kind}:${t.checkout}`;
    case "compareCommits":
      return `${t.kind}:${t.checkout}:${t.from}:${t.ref}`;
    case "fileAt":
      return `${t.kind}:${t.checkout}:${t.path}@${t.ref}`;
    case "compareFiles":
    case "compareFolders":
      return `${t.kind}:${t.checkout}:${t.path}:${t.with}`;
    case "lineHistory":
      return `${t.kind}:${t.checkout}:${t.path}:${t.start}-${t.end}`;
    case "review":
    case "merge":
    case "stashes":
      return `${t.kind}:${t.checkout}`;
    case "session":
    case "sessionInfo":
    case "branchSummary":
      return `${t.kind}:${t.sessionId}`;
    case "pane":
      return `${t.kind}:${t.pane}`;
    case "conversation":
      return `${t.kind}:${t.projectId}:${t.conversationId}`;
    case "external":
      return `${t.kind}:${t.path}`;
    default:
      return t.kind;
  }
}

export const activeTab = (g: Group): Tab | undefined => g.tabs[g.active];

/** The name of a file outside the project, whose path may have either slash. */
export const externalName = (path: string) => path.slice(Math.max(path.lastIndexOf("/"), path.lastIndexOf("\\")) + 1);

/** The tab that shows a place a language server named: the file, or one outside the project, read only. */
export function locationTab(at: Pick<LSPLocation, "path" | "external" | "range">, checkout: string): Tab {
  const line = at.range.start.line + 1;
  const col = at.range.start.character + 1;
  return at.external ? { kind: "external", path: at.path, line, col } : { kind: "file", path: at.path, checkout, line, col };
}

/** The file a tab holds open to change: a file's, a conflict's, or the left of a file comparison. */
export const heldFile = (t: Tab): { path: string; checkout: string } | undefined =>
  t.kind === "file" || t.kind === "conflict" || t.kind === "compareFiles" ? { path: t.path, checkout: t.checkout } : undefined;

export function find(l: Layout, id: string): { group: number; index: number } | undefined {
  for (let group = 0; group < l.groups.length; group++) {
    const index = l.groups[group]!.tabs.findIndex((t) => tabId(t) === id);
    if (index >= 0) return { group, index };
  }
  return undefined;
}

export type Width = "wide" | "full" | "medium" | "narrow" | "phone";

/** Where there is room for one editor group and no tool window beside it. */
export const isSmall = (width: Width) => width === "narrow" || width === "phone";

/** The window's size, and whether its pointer is a finger. */
export interface Viewport {
  width: number;
  height: number;
  touch: boolean;
}

export const viewportOf = (w: Pick<Window, "innerWidth" | "innerHeight" | "matchMedia">): Viewport => ({
  width: w.innerWidth,
  height: w.innerHeight,
  touch: !!w.matchMedia?.("(pointer: coarse)").matches,
});

// A touch screen whose short side is under this is a phone, whichever way it is turned.
const phoneSide = 600;

/**
 * The layout a window gets, by its width. A phone turned on its side stays a
 * phone, and a window with a mouse, such as a desktop one at 200% zoom, keeps
 * the desk however narrow it is. A width alone, with nothing said of touch,
 * is a phone under 700 px.
 */
export function widthClass(view: number | Viewport): Width {
  const v = typeof view === "number" ? { width: view, height: view, touch: undefined } : view;
  if (v.touch && Math.min(v.width, v.height) < phoneSide) return "phone";
  const px = v.width;
  if (px >= 1920) return "wide";
  if (px >= 1440) return "full";
  if (px >= 1100) return "medium";
  if (px >= 700 || v.touch === false) return "narrow";
  return "phone";
}

export const groupsAllowed = (w: Width): number => (w === "wide" ? 3 : w === "full" || w === "medium" ? 2 : 1);

export const clamp = (n: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, n));
