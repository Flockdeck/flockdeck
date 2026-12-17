// What the language servers know, as the window holds it. The editor's buffers
// are sent to the host as they change; errors come back as events.
import { MaxLSPText, type LSPAction, type LSPInlayHint, type LSPHierarchyItem, type LSPPrepareRename, type LSPSignatureHelp, type LSPDiagnostic, type LSPFileDiagnostics, type LSPFold, type LSPLocation, type LSPPosition, type LSPRange, type LSPServer, type LSPTextEdit } from "../../../../proto/ts/proto.ts";
import { createStore, type Store } from "../../app/store.ts";
import type { LineChange } from "../../search/picks.ts";
import { fileKey, isDirty, type Buffers, type FileRef } from "../../files/buffers.ts";
import type { Transport } from "../../net/transport.ts";
import { indentOf } from "../indent.ts";
import { visible } from "../../app/text.ts";

interface FileProblems {
  ref: FileRef;
  language: string;
  list: LSPDiagnostic[];
}

export interface Usages {
  /** Usages of a name, or, when there are several, the places it is defined or implemented, or its type is defined. */
  kind?: Places;
  query: string;
  checkout: string;
  locations: LSPLocation[];
  truncated: boolean;
}

/** The kinds of place a name can be gone to. */
export type Places = "definitions" | "implementations" | "typeDefinitions";

const placesMethod = { definitions: "lsp.definition", implementations: "lsp.implementation", typeDefinitions: "lsp.typeDefinition" } as const;

/** A call or type hierarchy, shown from the function or type at its root. */
export interface Hierarchy {
  kind: LSPHierarchyKind;
  projectId: string;
  checkout: string;
  root: LSPHierarchyItem;
  items: LSPHierarchyItem[];
  truncated: boolean;
}

export type LSPHierarchyKind = "callers" | "callees" | "supertypes" | "subtypes";

interface LspState {
  /** By server key: project, checkout and language. */
  servers: Record<string, LSPServer>;
  /** By file key. */
  problems: Record<string, FileProblems>;
  usages: Usages | undefined;
  hierarchy: Hierarchy | undefined;
  /** The severities the Problems view lists. */
  problemsShown: readonly Severity[];
}

const extensions = /\.(go|ts|tsx|mts|cts|js|jsx|mjs|cjs|py|pyi)$/i;

export const hasServer = (path: string) => extensions.test(path);

const names: Record<string, string> = { go: "Go", typescript: "TypeScript", python: "Python" };
export const languageName = (language: string) => names[language] ?? language;

const serverKey = (s: { projectId: string; checkout?: string; language: string }) => `${s.projectId}\n${s.checkout ?? ""}\n${s.language}`;

/** Where each line of text starts. Lines end as language servers count them. */
function lineStarts(text: string): number[] {
  const out = [0];
  const ends = /\r\n|\r|\n/g;
  while (ends.exec(text)) out.push(ends.lastIndex);
  return out;
}

function offsetOf(text: string, starts: number[], p: LSPPosition): number {
  if (p.line >= starts.length) return text.length;
  const from = starts[p.line]!;
  let end = p.line + 1 < starts.length ? starts[p.line + 1]! : text.length;
  while (end > from && (text[end - 1] === "\n" || text[end - 1] === "\r")) end--;
  return Math.min(from + p.character, end);
}

/** The text with the edits made. They are all against the text as it was. */
/** One place an edit changes, on its first line, as Replace in files shows a match. */
export type EditMatch = LineChange;

/** Where edits change a text, in order, as a preview shows them. */
export function editMatches(text: string, edits: LSPTextEdit[]): EditMatch[] {
  const lines = text.split("\n").map((l) => l.replace(/\r$/, ""));
  return [...edits]
    .sort((a, b) => a.range.start.line - b.range.start.line || a.range.start.character - b.range.start.character)
    .map((e) => {
      const { start, end } = e.range;
      const first = lines[start.line] ?? "";
      const last = lines[end.line] ?? "";
      const gone = start.line === end.line ? first.slice(start.character, end.character) : [first.slice(start.character), ...lines.slice(start.line + 1, end.line), last.slice(0, end.character)].join("\n");
      return { line: start.line + 1, before: first.slice(0, start.character), text: gone, with: e.newText, after: last.slice(end.character) };
    });
}

/** The text a range covers when it is on one line, as a rename's starting name; otherwise nothing. */
export function textIn(text: string, r: LSPRange): string {
  if (r.start.line !== r.end.line) return "";
  return (text.split("\n")[r.start.line] ?? "").slice(r.start.character, r.end.character);
}

export function applyEdits(text: string, edits: LSPTextEdit[]): string {
  const starts = lineStarts(text);
  const at = edits
    .map((e, i) => ({ from: offsetOf(text, starts, e.range.start), to: offsetOf(text, starts, e.range.end), text: e.newText, i }))
    // Last first, and two insertions at one place stay in their order.
    .sort((a, b) => b.from - a.from || b.i - a.i);
  const eol = text.includes("\r\n") ? "\r\n" : "\n";
  for (const e of at) text = text.slice(0, e.from) + e.text.replace(/\r\n|\n/g, eol) + text.slice(e.to);
  return text;
}

export class Lsp {
  readonly store: Store<LspState> = createStore<LspState>({ servers: {}, problems: {}, usages: undefined, hierarchy: undefined, problemsShown: ["errors", "warnings"] });
  #transport: Transport;
  #buffers: Buffers;
  #mayAsk: () => boolean;
  #delay: number;
  /** The text the host was last given, by file key, and when it has it. */
  #sent = new Map<string, { ref: FileRef; text: string; done: Promise<void> }>();
  #timers = new Map<string, ReturnType<typeof setTimeout>>();
  // Texts found too large to send, so that they are not measured again on
  // every change to any buffer.
  #tooLarge = new Map<string, string>();
  #offs: (() => void)[];
  // Diagnostics as they come, by file, applied together: a server sends them
  // for thousands of files as a project loads, and each change to the store
  // has every view read the problems again.
  #arrived = new Map<string, LSPFileDiagnostics>();
  #applying: ReturnType<typeof setTimeout> | undefined;

  constructor(transport: Transport, buffers: Buffers, mayAsk: () => boolean, delay = 300) {
    this.#transport = transport;
    this.#buffers = buffers;
    this.#mayAsk = mayAsk;
    this.#delay = delay;
    this.#offs = [
      buffers.store.subscribe(() => this.#follow()),
      transport.on("lsp.status", (s) => this.#server(s)),
      transport.on("lsp.diagnostics", (d) => this.#arrive(d)),
    ];
  }

  dispose(): void {
    this.#timers.forEach((t) => clearTimeout(t));
    clearTimeout(this.#applying);
    this.#offs.forEach((off) => off());
  }

  /** A new connection knows nothing of what the last one was told. */
  async load(projectId: string, checkout: string): Promise<void> {
    this.#sent.clear();
    this.#arrived.clear();
    this.store.set({ servers: {}, problems: {} });
    try {
      const r = await this.#transport.call("lsp.status", { projectId, checkout });
      r.servers.forEach((s) => this.#server(s));
      this.#problems(r.files);
    } catch {
      // A host without language servers has nothing to show.
    }
    this.#follow();
  }

  #server(s: LSPServer): void {
    this.store.set((st) => ({ servers: { ...st.servers, [serverKey(s)]: s } }));
  }

  /** Within a frame of each other, a file's latest diagnostics count, and all go to the store at once. */
  #arrive(d: LSPFileDiagnostics): void {
    this.#arrived.set(fileKey({ projectId: d.projectId, checkout: d.checkout ?? "", path: d.path }), d);
    this.#applying ??= setTimeout(() => {
      this.#applying = undefined;
      const files = [...this.#arrived.values()];
      this.#arrived.clear();
      this.#problems(files);
    }, 16);
  }

  #problems(files: LSPFileDiagnostics[]): void {
    if (files.length === 0) return;
    this.store.set((st) => {
      const problems = { ...st.problems };
      for (const f of files) {
        const ref = { projectId: f.projectId, checkout: f.checkout ?? "", path: f.path };
        if (f.diagnostics.length === 0) delete problems[fileKey(ref)];
        else problems[fileKey(ref)] = { ref, language: f.language, list: f.diagnostics };
      }
      return { problems };
    });
  }

  server(ref: { projectId: string; checkout: string }, language: string): LSPServer | undefined {
    return this.store.get().servers[serverKey({ ...ref, language })];
  }

  // Opens, changes and closes in the host as the buffers do.
  #follow(): void {
    const all = this.#buffers.store.get().all;
    for (const [key, { ref }] of this.#sent) {
      if (all[key]?.status === "ready") continue;
      this.#sent.delete(key);
      void this.#transport.call("lsp.close", ref).catch(() => {});
    }
    for (const key of this.#tooLarge.keys()) if (all[key]?.status !== "ready") this.#tooLarge.delete(key);
    if (!this.#mayAsk()) return;
    for (const [key, b] of Object.entries(all)) {
      if (b.status !== "ready" || !hasServer(b.ref.path) || this.#sent.get(key)?.text === b.text || this.#tooLarge.get(key) === b.text) continue;
      clearTimeout(this.#timers.get(key));
      // A file just opened is sent at once; typing waits for a pause.
      if (!this.#sent.has(key)) void this.flush(key);
      else this.#timers.set(key, setTimeout(() => void this.flush(key), this.#delay));
    }
  }

  /**
   * Gives the host the buffer's text now, so an answer is about what is shown.
   * True when the server then holds exactly that text: false for a file too
   * large to send, a send that failed, or one forgotten on a reconnect, when
   * the server may still hold an older text.
   */
  async flush(key: string): Promise<boolean> {
    clearTimeout(this.#timers.get(key));
    this.#timers.delete(key);
    const b = this.#buffers.get(key);
    if (!b || b.status !== "ready" || !hasServer(b.ref.path) || !this.#mayAsk()) return false;
    // Sent already, maybe not yet taken: a question asked now must wait for it,
    // or the host could answer it about the text before.
    const sent = this.#sent.get(key);
    if (sent?.text === b.text) return sent.done.then(() => this.#sent.get(key) === sent);
    // A character is one to three bytes, so only a text between a third of
    // the limit and the limit needs counting.
    if (this.#tooLarge.get(key) === b.text) return false;
    this.#tooLarge.delete(key);
    if (b.text.length > MaxLSPText || (b.text.length * 3 > MaxLSPText && new TextEncoder().encode(b.text).length > MaxLSPText)) {
      this.#tooLarge.set(key, b.text);
      return false;
    }
    const done = this.#transport.call("lsp.sync", { ...b.ref, text: b.text }).then(
      (r) => {
        if (r.server.language) this.#server(r.server);
      },
      () => {
        if (this.#sent.get(key)?.done === done) this.#sent.delete(key); // sent again with the next change
      },
    );
    const entry = { ref: b.ref, text: b.text, done };
    this.#sent.set(key, entry);
    return done.then(() => this.#sent.get(key) === entry);
  }

  /**
   * The text of a file as the server now holds it, which an answer's ranges
   * are about. Refused when the server's copy may be older.
   */
  async #synced(key: string): Promise<string> {
    const text = this.#buffers.get(key)?.text;
    if (text === undefined || !(await this.flush(key))) throw new Error("the language server has not caught up with the file yet. Try again in a moment");
    return text;
  }

  async #at(ref: FileRef, p: LSPPosition) {
    await this.flush(fileKey(ref));
    return { ...ref, line: p.line, character: p.character };
  }

  async hover(ref: FileRef, p: LSPPosition) {
    return this.#transport.call("lsp.hover", await this.#at(ref, p));
  }

  /**
   * Where a name is defined or implemented, or its type defined. One place is
   * returned to go to; several (an overload, the implementations of an
   * interface method) are listed with the usages instead, and none is
   * returned.
   */
  async places(kind: Places, ref: FileRef, p: LSPPosition, query: string): Promise<{ to?: LSPLocation; listed: boolean }> {
    const r = await this.#transport.call(placesMethod[kind], await this.#at(ref, p));
    if (r.locations.length <= 1) return { ...(r.locations[0] ? { to: r.locations[0] } : {}), listed: false };
    this.store.set({ usages: { kind, query, checkout: ref.checkout, locations: r.locations, truncated: r.truncated } });
    return { listed: true };
  }

  /** One level of a hierarchy at a place: what is there, and the items under it. */
  async hierarchyAt(ref: FileRef, p: LSPPosition, kind: LSPHierarchyKind) {
    return this.#transport.call("lsp.hierarchy", { ...(await this.#at(ref, p)), kind });
  }

  /** Shows the hierarchy of what is at a place in the dock; false when nothing there has one. */
  async showHierarchy(ref: FileRef, p: LSPPosition, kind: LSPHierarchyKind): Promise<boolean> {
    const h = await this.hierarchyAt(ref, p, kind);
    if (!h.item) return false;
    this.store.set({ hierarchy: { kind, projectId: ref.projectId, checkout: ref.checkout, root: h.item, items: h.items, truncated: h.truncated } });
    return true;
  }

  async usages(ref: FileRef, p: LSPPosition, query: string): Promise<Usages> {
    const r = await this.#transport.call("lsp.references", await this.#at(ref, p));
    const usages = { query, checkout: ref.checkout, locations: r.locations, truncated: r.truncated };
    this.store.set({ usages });
    return usages;
  }

  /**
   * The quick fixes and refactorings for a range. Each is kept with the text
   * of the files it edits as they were when it was asked about, so that one
   * made after those changed is refused rather than put in the wrong place.
   */
  async actions(ref: FileRef, from: LSPPosition, to: LSPPosition): Promise<LSPAction[]> {
    const texts = await this.#texts(ref);
    const list = (await this.#transport.call("lsp.codeActions", { ...ref, range: { start: from, end: to } })).actions;
    for (const a of list) this.#asked.set(a, texts);
    return list;
  }

  /**
   * The texts the server holds now, before a question whose answer may edit
   * them: the file asked about, which must be the one it holds, and every
   * other open file of its checkout, each given to it first. null is a file
   * the server may hold an older text of, which an answer must not edit.
   */
  async #texts(ref: FileRef): Promise<ReadonlyMap<string, string | null>> {
    const others = Object.values(this.#buffers.store.get().all).filter(
      (b) => b.status === "ready" && b.ref.projectId === ref.projectId && b.ref.checkout === ref.checkout && b.ref.path !== ref.path,
    );
    const [text, ...held] = await Promise.all([
      this.#synced(fileKey(ref)),
      ...others.map(async (b) => {
        const text = b.text;
        const held = !hasServer(b.ref.path) || (await this.flush(fileKey(b.ref)));
        return [b.ref.path, held ? text : null] as const;
      }),
    ]);
    return new Map([[ref.path, text as string], ...(held as (readonly [string, string | null])[])]);
  }

  /** Each action's texts as they were asked about, so one made after they changed is refused. */
  #asked = new WeakMap<LSPAction, ReadonlyMap<string, string | null>>();

  /** The server's tidying of a file's imports, or undefined when it has none to make. */
  async organizeImports(ref: FileRef, end: LSPPosition): Promise<LSPAction | undefined> {
    const list = await this.actions(ref, { line: 0, character: 0 }, end);
    return list.find((a) => a.kind === "source.organizeImports" || a.kind?.startsWith("source.organizeImports."));
  }

  async completion(ref: FileRef, p: LSPPosition) {
    return this.#transport.call("lsp.completion", await this.#at(ref, p));
  }

  /** The documentation of an item of the last completion list. */
  completionDoc(ref: FileRef, list: number, item: number) {
    return this.#transport.call("lsp.completionDoc", { ...ref, list, item });
  }

  /** The edits that format a file, or a range of it. */
  async format(ref: FileRef, options: { tabSize: number; insertSpaces: boolean }, range?: LSPRange): Promise<LSPTextEdit[]> {
    await this.flush(fileKey(ref));
    return (await this.#transport.call("lsp.format", { ...ref, ...options, ...(range ? { range } : {}) })).edits;
  }

  /**
   * Reformats an open file's text as its server would, in the indent the
   * file uses. Text typed while the server worked is left as it is.
   */
  async formatBuffer(ref: FileRef): Promise<void> {
    const key = fileKey(ref);
    const text = await this.#synced(key);
    const indent = indentOf(text, ref.path);
    const edits = await this.format(ref, indent === "\t" ? { tabSize: 4, insertSpaces: false } : { tabSize: indent.length, insertSpaces: true });
    if (edits.length && this.#buffers.get(key)?.text === text) this.#buffers.replace(key, applyEdits(text, edits));
  }

  /** The pieces of code around a place, smallest first, as the file's server sees them. */
  async selectionRanges(ref: FileRef, p: LSPPosition): Promise<LSPRange[]> {
    return (await this.#transport.call("lsp.selectionRanges", await this.#at(ref, p))).ranges;
  }

  /** The lines the file's server says can be folded. */
  async folds(ref: FileRef): Promise<LSPFold[]> {
    await this.flush(fileKey(ref));
    return (await this.#transport.call("lsp.folds", ref)).folds;
  }

  /** What a rename at a place would rename: refused when there is nothing there. */
  async prepareRename(ref: FileRef, p: LSPPosition): Promise<LSPPrepareRename> {
    return this.#transport.call("lsp.prepareRename", await this.#at(ref, p));
  }

  /** The signatures of the call being typed at a place. */
  async signatureHelp(ref: FileRef, p: LSPPosition): Promise<LSPSignatureHelp> {
    return this.#transport.call("lsp.signatureHelp", await this.#at(ref, p));
  }

  /** The server's notes, such as types and argument names, for a range of a file. */
  async inlayHints(ref: FileRef, range: LSPRange): Promise<LSPInlayHint[]> {
    await this.flush(fileKey(ref));
    return (await this.#transport.call("lsp.inlayHints", { ...ref, range })).hints;
  }

  /** The edits that rename what is at a place, for apply. */
  async rename(ref: FileRef, p: LSPPosition, newName: string): Promise<LSPAction> {
    const texts = await this.#texts(ref);
    const action = await this.#transport.call("lsp.rename", { ...ref, line: p.line, character: p.character, newName });
    this.#asked.set(action, texts);
    return action;
  }

  /**
   * The edits, such as imports, that the running servers make for moving
   * from to to, to the files as they are before the move. None when no
   * server offers them.
   */
  async willMove(place: Omit<FileRef, "path">, from: string, to: string): Promise<LSPAction> {
    return this.#transport.call("lsp.willMove", { ...place, path: from, to });
  }

  /** Tells the running servers that from moved to to. */
  async moved(place: Omit<FileRef, "path">, from: string, to: string): Promise<void> {
    await this.#transport.call("lsp.moved", { ...place, path: from, to });
  }

  /** A file's structure: its symbols, by what holds what. */
  async structure(ref: FileRef) {
    await this.flush(fileKey(ref));
    return this.#transport.call("lsp.symbols", ref);
  }

  /** The checkout's symbols whose names match query. */
  async searchSymbols(projectId: string, checkout: string, query: string) {
    return this.#transport.call("lsp.workspaceSymbols", { projectId, checkout, query });
  }

  async restart(s: LSPServer): Promise<void> {
    await this.#transport.call("lsp.restart", { projectId: s.projectId, checkout: s.checkout ?? "", language: s.language });
    // The files are the host's already; it opens them again.
  }

  /**
   * Makes a quick fix in the buffers, leaving them unsaved. Returns the files
   * changed. Nothing is changed if one of them cannot be edited.
   */
  async apply(ref: FileRef, action: LSPAction): Promise<string[]> {
    const targets = await this.#targets(ref, action);
    for (const t of targets) {
      const key = fileKey(t.ref);
      this.#buffers.replace(key, applyEdits(this.#buffers.get(key)!.text, t.edits));
    }
    return targets.map((t) => t.ref.path);
  }

  /** The files an action changes, each opened and ready to edit; refused if one is not. */
  async #targets(ref: FileRef, action: LSPAction) {
    const targets = action.files.map((f) => ({ ref: { ...ref, path: f.path }, edits: f.edits }));
    for (const t of targets) {
      await this.#buffers.open(t.ref);
      const b = this.#buffers.get(fileKey(t.ref));
      if (b?.status !== "ready" || b.disk) throw new Error(`${visible(t.ref.path)} cannot be edited now`);
      const was = this.#asked.get(action)?.get(t.ref.path);
      if (was === null) throw new Error(`the language server had not caught up with ${visible(t.ref.path)}. Ask again`);
      if (was !== undefined && b.text !== was) throw new Error(`${visible(t.ref.path)} changed since this was offered. Ask again`);
    }
    return targets;
  }

  /**
   * What an action would change in each file, and whether the file holds
   * unsaved edits, which the action is then left among, unsaved.
   */
  async preview(ref: FileRef, action: LSPAction): Promise<EditPreview[]> {
    return (await this.#targets(ref, action)).map((t) => {
      const b = this.#buffers.get(fileKey(t.ref))!;
      return { path: t.ref.path, matches: editMatches(b.text, t.edits), unsaved: isDirty(b) };
    });
  }

  /**
   * Makes an action and saves each file it changed that had no unsaved edits
   * before, so the host's local history keeps the version before it. Returns
   * the files left unsaved: those that had edits of their own, and any whose
   * save failed.
   */
  async applyAndSave(ref: FileRef, action: LSPAction): Promise<string[]> {
    const before = new Set((await this.preview(ref, action)).filter((f) => f.unsaved).map((f) => f.path));
    const changed = await this.apply(ref, action);
    const left: string[] = [];
    for (const path of changed) {
      if (before.has(path) || !(await this.#buffers.save(fileKey({ ...ref, path })))) left.push(path);
    }
    return left;
  }
}

/** One file of an action's preview. */
export interface EditPreview {
  path: string;
  matches: EditMatch[];
  unsaved: boolean;
}

/** "TypeScript: 1 error" for each language with errors in this checkout. */
/** The severities the Problems view tells apart: errors, warnings, and information with hints. */
export type Severity = "errors" | "warnings" | "info";

export const severityOf = (d: LSPDiagnostic): Severity => (d.severity === 1 ? "errors" : d.severity === 2 ? "warnings" : "info");

/** The most problems the Problems view lists; the counts are of all of them. */
export const maxProblemsShown = 1000;

/**
 * The checkout's problems of the severities shown, by file in path order and
 * by place in each, at most maxProblemsShown; cut says some were left out.
 * The counts are of every severity, shown or not.
 */
// Each file's problems of the severities shown, in order, kept while the
// file's problems are the same object: diagnostics come a file at a time, so
// the other files' lists stay the same and their rows need not redraw.
const sortedLists = new WeakMap<FileProblems, { shown: string; list: LSPDiagnostic[] }>();

function sortedList(f: FileProblems, shown: ReadonlySet<Severity>): LSPDiagnostic[] {
  const key = [...shown].sort().join();
  const kept = sortedLists.get(f);
  if (kept?.shown === key) return kept.list;
  const list = f.list.filter((d) => shown.has(severityOf(d))).sort((a, b) => a.range.start.line - b.range.start.line || a.range.start.character - b.range.start.character);
  sortedLists.set(f, { shown: key, list });
  return list;
}

export function problemGroups(problems: LspState["problems"], projectId: string, checkout: string, shown: ReadonlySet<Severity>) {
  const counts: Record<Severity, number> = { errors: 0, warnings: 0, info: 0 };
  const files = Object.values(problems)
    .filter((f) => f.ref.projectId === projectId && f.ref.checkout === checkout)
    .sort((a, b) => a.ref.path.localeCompare(b.ref.path));
  const groups: { ref: FileRef; list: LSPDiagnostic[] }[] = [];
  let listed = 0;
  let cut = false;
  for (const f of files) {
    for (const d of f.list) counts[severityOf(d)]++;
    const list = sortedList(f, shown);
    if (!list.length) continue;
    const room = maxProblemsShown - listed;
    if (room <= 0) {
      cut = true;
      continue;
    }
    if (list.length > room) cut = true;
    groups.push({ ref: f.ref, list: list.length > room ? list.slice(0, room) : list });
    listed += Math.min(list.length, room);
  }
  return { groups, counts, cut };
}

export function errorCounts(problems: LspState["problems"], projectId: string, checkout: string): { language: string; errors: number }[] {
  const counts: Record<string, number> = {};
  for (const f of Object.values(problems)) {
    if (f.ref.projectId !== projectId || f.ref.checkout !== checkout) continue;
    const n = f.list.filter((d) => d.severity === 1).length;
    if (n) counts[f.language] = (counts[f.language] ?? 0) + n;
  }
  return Object.entries(counts).sort().map(([language, errors]) => ({ language, errors }));
}
