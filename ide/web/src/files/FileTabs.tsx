// The editor tab of a file and its compare view.
import { lazy } from "../app/lazy.tsx";
import { useEffect, useMemo, useState } from "preact/hooks";
import { Banner, Button, Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { Changed } from "./Changed.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import { errorText } from "../app/errors.ts";
import { locationTab, tabId, type Tab } from "../app/layout.ts";
import { useSelect } from "../app/store.ts";
import type { Annotate } from "../editor/CodeEditor.tsx";
import { CodeEditor, Compare } from "../editor/views.ts";
import { changedLines } from "../changes/diff.ts";
import type { Crumb, Intelligence } from "../editor/lsp/extension.ts";
import { Fragment } from "preact";
import { hasServer, textIn } from "../editor/lsp/model.ts";
import type { Controller } from "../app/controller.ts";
import { fileKey, isDirty, type Buffer, type FileRef } from "./buffers.ts";
import { useHeld } from "./held.ts";
import { download, saveToBrowser } from "./download.ts";
import { baseOf } from "./paths.ts";
import { fileItems } from "./fileMenu.ts";
import { isScratch } from "../scratch/model.ts";
import { bookmarksOf } from "../nav/places.ts";
import { crumbPath } from "../sessions/model.ts";
import { breakpointLooks, stoppedLine } from "../debug/debug.ts";
import { spansIn } from "../testing/tests.ts";
import { runActions, type RunWindow } from "../testing/marks.ts";
import { MaxFileSize, type BlameResult, type LSPAction, type LSPTextEdit } from "../../../proto/ts/proto.ts";
import { plural, visible } from "../app/text.ts";
import { OwnerButton } from "../app/owner.tsx";

type FileTabOf<K> = Extract<Tab, { kind: K }>;

/** Holds the file open as text while the caller shows it. */
export function useBuffer(tab: { path: string; checkout: string }) {
  const app = useApp();
  const ref = app.fileRef(tab);
  const key = fileKey(ref);
  const buffer = useHeld(key);
  const connected = useAppPick("conn", "projectId").conn.status === "connected";
  useEffect(() => {
    if (connected) void app.buffers.open(ref);
  }, [key, connected]);
  return { key, buffer };
}

/** The file's place, then the functions and types the cursor is in; a click on one goes to its name. */
function Crumbs(p: { path: string; checkout: string; symbols: Crumb[] }) {
  const app = useApp();
  useAppPick("projects", "projectId");
  return (
    <div class="crumbs">
      {crumbPath(app.project, p.checkout, p.path)}
      {p.symbols.map((s) => (
        <Fragment key={`${s.line}:${s.col}`}>
          {" › "}
          <button type="button" class="crumb" onClick={() => app.open({ kind: "file", path: p.path, checkout: p.checkout, line: s.line, col: s.col })}>
            {visible(s.name)}
          </button>
        </Fragment>
      ))}
    </div>
  );
}

const sameCrumbs = (a: Crumb[], b: Crumb[]) => a.length === b.length && a.every((c, i) => c.name === b[i]!.name && c.line === b[i]!.line && c.col === b[i]!.col);

/** What a file's run marks need from the window: each runs in the file's checkout, which may not be the window's. */
const runWindow = (app: Controller, checkout: string): RunWindow => ({
  tests: { start: (run, only, coverage) => app.desk.tests.start(run, only, coverage, checkout), startOne: (dir, test) => app.desk.tests.startOne(dir, test, checkout) },
  debug: {
    start: (run) => app.desk.debug.start(run, checkout),
    startTest: (dir, test) => app.desk.debug.startTest(dir, test, checkout),
    startJSTest: (run, file, name) => app.desk.debug.startJSTest(run, file, name, checkout),
  },
  runs: { start: (run) => app.desk.runs.start(run, checkout), save: (run) => app.desk.runs.save(run) },
  configs: () => app.state.runs,
  attempt: (action) => app.attempt(action),
  say: (text) => app.say(text),
  showRuns: () => app.open({ kind: "runs" }),
});

/** What the editor of one file asks the language server, and what happens then. */
function intelligenceFor(app: Controller, ref: FileRef): Intelligence {
  return {
    async hover(at) {
      // A server that is absent or still starting has no hover, and says nothing.
      try {
        const h = await app.desk.lsp.hover(ref, at);
        return h.text ? { text: h.text } : undefined;
      } catch {
        return undefined;
      }
    },
    goTo(kind, at, word) {
      const what = { definitions: "definition", implementations: "implementation", typeDefinitions: "type definition" }[kind];
      void app.attempt(async () => {
        const { to, listed } = await app.desk.lsp.places(kind, ref, at, word);
        if (listed) return app.showDock("usages");
        if (!to) return app.say(`No ${what} found`);
        app.open(locationTab(to, ref.checkout));
      });
    },
    hierarchy(at, kind) {
      void app.attempt(async () => {
        if (!(await app.desk.lsp.showHierarchy(ref, at, kind === "calls" ? "callers" : "supertypes"))) return app.say(kind === "calls" ? "No function here to show the calls of" : "No type here to show the hierarchy of");
        app.showDock("hierarchy");
      });
    },
    usages(at, word) {
      void app.attempt(async () => {
        await app.desk.lsp.usages(ref, at, word);
        app.showDock("usages");
      });
    },
    symbols: () => app.store.set({ command: { chip: "Symbols" } }),
    async format(range, options) {
      let edits: LSPTextEdit[] | undefined;
      await app.attempt(async () => void (edits = await app.desk.lsp.format(ref, options, range)));
      return edits;
    },
    async selectionRanges(at) {
      // Like folds: without a server the syntax tree's pieces, and nothing is said.
      try {
        const ranges = await app.desk.lsp.selectionRanges(ref, at);
        return ranges.length ? ranges : undefined;
      } catch {
        return undefined;
      }
    },
    async folds() {
      // Like hover: without a server the syntax folds, and nothing is said.
      try {
        return await app.desk.lsp.folds(ref);
      } catch {
        return undefined;
      }
    },
    async complete(at) {
      // Like hover: a server that cannot answer offers nothing, and says nothing.
      try {
        return await app.desk.lsp.completion(ref, at);
      } catch {
        return undefined;
      }
    },
    async completionDoc(list, item) {
      try {
        return await app.desk.lsp.completionDoc(ref, list, item);
      } catch {
        return undefined;
      }
    },
    async actions(from, to) {
      let list: Awaited<ReturnType<Intelligence["actions"]>> = [];
      await app.attempt(async () => void (list = await app.desk.lsp.actions(ref, from, to)));
      return list;
    },
    apply(action) {
      void app.attempt(() => applyAction(app, ref, action));
    },
    organizeImports(end) {
      void app.attempt(async () => {
        const action = await app.desk.lsp.organizeImports(ref, end);
        if (!action) return app.say("Nothing to change in the imports.");
        await applyAction(app, ref, action);
      });
    },
    async signature(at) {
      // Like hover: a server that cannot answer shows nothing, and says nothing.
      try {
        const help = await app.desk.lsp.signatureHelp(ref, at);
        return help.signatures.length ? help : undefined;
      } catch {
        return undefined;
      }
    },
    async hints(range) {
      if (!app.state.settings.editor.inlayHints) return undefined;
      try {
        return await app.desk.lsp.inlayHints(ref, range);
      } catch {
        return undefined;
      }
    },
    rename(at, word) {
      void app.attempt(async () => {
        // The server says first whether there is something here to rename.
        const where = await app.desk.lsp.prepareRename(ref, at);
        const text = app.buffers.get(fileKey(ref))?.text ?? "";
        const named = where.placeholder || textIn(text, where.range) || word;
        app.store.set({
          dialog: {
            kind: "rename",
            title: named ? `Rename ${named}` : "Rename",
            value: named,
            // A refusal is shown in the dialog, which stays open; otherwise the preview replaces it.
            run: async (name) => {
              const action = await app.desk.lsp.rename(ref, at, name);
              const files = await app.desk.lsp.preview(ref, action);
              app.store.set({ dialog: { kind: "edits", title: action.title, files, action: "Rename", run: () => applyRename(app, ref, action) } });
            },
          },
        });
      });
    },
  };
}

/**
 * Makes a rename and saves what it changed, so local history keeps each
 * file's version before. Files with unsaved edits of their own keep the
 * rename unsaved with them, and are put on screen.
 */
async function applyRename(app: Controller, ref: FileRef, action: LSPAction): Promise<void> {
  const left = await app.desk.lsp.applyAndSave(ref, action);
  for (const path of left) if (path !== ref.path) app.open({ kind: "file", path, checkout: ref.checkout });
  if (left.some((p) => p !== ref.path)) app.open({ kind: "file", path: ref.path, checkout: ref.checkout });
  const n = action.files.length;
  app.say(left.length ? `Renamed in ${plural(n, "file")}. Left unsaved: ${left.join(", ")}.` : `Renamed in ${plural(n, "file")} and saved.`);
}

/** Makes a quick fix in the buffers, leaving them unsaved. */
async function applyAction(app: Controller, ref: FileRef, action: LSPAction): Promise<void> {
  const changed = await app.desk.lsp.apply(ref, action);
  // Every changed file is on screen, so no unsaved text is out of sight.
  for (const path of changed) if (path !== ref.path) app.open({ kind: "file", path, checkout: ref.checkout });
  if (changed.some((p) => p !== ref.path)) app.open({ kind: "file", path: ref.path, checkout: ref.checkout });
}

function useChangedLines(tab: { path: string; checkout: string }, revision: number | undefined) {
  const app = useApp();
  const { projectId, status, conn, repos } = useAppPick("projectId", "status", "conn", "repos");
  const [lines, setLines] = useState<number[]>([]);
  useEffect(() => {
    if (conn.status !== "connected") return;
    // In a folder of repositories, the file is diffed in the one that holds it.
    const at = app.gitFile(tab.checkout, tab.path);
    if (!at) return setLines([]);
    let current = true;
    app.transport.call("vcs.diff", { projectId: projectId!, ...at, staged: false }).then(
      (r) => current && setLines(r.binary ? [] : changedLines(r.diff)),
      // Not a git folder: nothing is marked.
      () => current && setLines([]),
    );
    return () => {
      current = false;
    };
  }, [tab.path, tab.checkout, status, conn.status, revision, repos]);
  return lines;
}

/**
 * The blame of a file while on is set, read again when the file is saved or
 * reloaded and when git's status changes. A refusal turns it off and is said.
 */
function useAnnotate(tab: { path: string; checkout: string }, on: boolean, off: () => void, buffer: Buffer | undefined): Annotate | undefined {
  const app = useApp();
  const { projectId, status, conn, repos } = useAppPick("projectId", "status", "conn", "repos");
  const [read, setRead] = useState<{ blame: BlameResult; text: string }>();
  // In a folder of repositories, the file is blamed in the one that holds it.
  const at = app.gitFile(tab.checkout, tab.path);
  const ready = buffer?.status === "ready";
  useEffect(() => {
    if (!on || !ready || conn.status !== "connected") return setRead(undefined);
    let current = true;
    // What was on disk when it was asked for, which the blame is of.
    const text = buffer!.saved;
    if (!at) {
      app.say("This file is in no git repository.");
      return off();
    }
    app.transport.call("vcs.blame", { projectId: projectId!, ...at }).then(
      (blame) => current && setRead({ blame, text }),
      (e: unknown) => {
        if (!current) return;
        app.say(errorText(e, app.machine));
        off();
      },
    );
    return () => {
      current = false;
    };
  }, [on, ready, tab.path, tab.checkout, status, conn.status, buffer?.version, repos]);
  return useMemo(
    () => read && { ...read, open: (c) => app.open({ kind: "commit", checkout: at?.checkout ?? tab.checkout, commit: c.id }) },
    [read, tab.checkout, at?.checkout],
  );
}

function DownloadFile({ tab }: { tab: { path: string; checkout: string } }) {
  const app = useApp();
  useAppPick("conn", "projectId");
  return (
    <OwnerButton
      small
      // not shown: the downloaded file's name
      onClick={() => void app.attempt(async () => saveToBrowser(baseOf(tab.path), await download(app.transport, app.fileRef(tab))))}
    >
      Download
    </OwnerButton>
  );
}

// Loaded once a merge has conflicts.
const DiskMerge = lazy(() => import("./DiskMerge.tsx").then((m) => m.DiskMerge), "Opening...");

export function FileTab({ tab }: { tab: FileTabOf<"file"> }) {
  const app = useApp();
  useAppPick("projectId", "conn", "layout");
  const { key, buffer } = useBuffer(tab);
  // Only what is about this file, so that another file's problems or a
  // debugger step elsewhere does not draw this editor again.
  const problems = useSelect(app.desk.lsp.store, (s) => s.problems[key]?.list, Object.is);
  const marks = useSelect(app.desk.nav.store, (s) => s.bookmarks, Object.is);
  const debugging = useSelect(app.desk.debug.store, (s) => ({ breakpoints: s.breakpoints[tab.path], unplaced: s.unplaced[tab.path], stopped: stoppedLine(s, tab.checkout, tab.path) }));
  const templates = useSelect(app.desk.templates.store, (s) => s.mine, Object.is);
  const bookmarks = useMemo(() => bookmarksOf(marks, tab), [marks, tab.checkout, tab.path]);
  const [symbols, setSymbols] = useState<Crumb[]>([]);
  const changed = useChangedLines(tab, buffer?.revision);
  const coverage = useSelect(app.desk.tests.store, (s) => (app.watchOnly ? undefined : spansIn(s, tab.checkout, tab.path)));
  const [annotating, setAnnotating] = useState(false);
  const annotate = useAnnotate(tab, annotating, () => setAnnotating(false), buffer);
  // A scratch file is in no repository and runs nothing: no history, blame,
  // breakpoints or test marks, which name a checkout's files.
  const scratch = isScratch(tab.checkout);
  const reload = () => {
    app.buffers.forget(key);
    void app.buffers.open(app.fileRef(tab));
  };
  let body;
  if (!buffer || buffer.status === "loading") body = <Loading text="Opening..." />;
  else if (buffer.status === "binary") {
    body = (
      <div class="centre">
        <b>This file is not text</b>
        <DownloadFile tab={tab} />
      </div>
    );
  } else if (buffer.status === "tooLarge") {
    body = (
      <div class="centre">
        <b>Too large to edit</b>
        <span class="muted">The limit is {MaxFileSize >> 20} MB.</span>
        <DownloadFile tab={tab} />
      </div>
    );
  } else if (buffer.status === "error") {
    body = (
      <Banner
        tone="error"
        title="Cannot open the file"
        actions={
          <>
            <Button small onClick={reload}>
              Try again
            </Button>
          </>
        }
      >
        <span>{buffer.error}</span>
      </Banner>
    );
  } else if (buffer.merging) {
    body = <DiskMerge bufferKey={key} path={tab.path} text={buffer.text} />;
  } else {
    body = (
      <>
          {buffer.disk && <Changed tabKey={key} buffer={buffer} tab={tab} />}
          {buffer.saveError && (
            <Banner
              tone="error"
              title="Not saved"
              actions={
                <>
                <Button small onClick={() => void app.save(key)}>
                  Try again
                </Button>
                </>
              }
            >
              <span>{buffer.saveError}</span>
            </Banner>
          )}
          <CodeEditor
            key={key}
            id={key}
            path={tab.path}
            text={buffer.text}
            revision={buffer.revision}
            readOnly={app.readOnly}
            bookmarks={bookmarks}
            onBookmarks={(lines) => app.desk.nav.moveBookmarks(tab, lines)}
            breakpoints={app.watchOnly || scratch ? undefined : (debugging.breakpoints ?? []).map((b) => b.line)}
            onBreakpoints={(lines) => void app.desk.debug.setLines(tab.path, lines)}
            breakpointLooks={breakpointLooks(debugging.breakpoints ?? [], debugging.unplaced)}
            onBreakpointMenu={(line) => app.store.set({ dialog: { kind: "breakpoint", path: tab.path, line } })}
            templates={templates}
            tests={!app.watchOnly && !app.readOnly && !scratch ? runActions(runWindow(app, tab.checkout), tab.path) : undefined}
            stopped={debugging.stopped}
            line={tab.line}
            col={tab.col}
            onJumped={() => app.landed(tab)}
            diagnostics={problems}
            changed={changed}
            coverage={coverage}
            intelligence={hasServer(tab.path) && !app.readOnly ? intelligenceFor(app, app.fileRef(tab)) : undefined}
            fileItems={({ start, end }) => [
              ...fileItems(app, tab.checkout, tab.path, { lines: { start, end, unsaved: isDirty(buffer) } }),
              ...(scratch ? [] : [{ label: annotating ? "Hide annotations" : "Annotate with git blame", run: () => setAnnotating(!annotating) }]),
            ]}
            annotate={annotate}
            onSymbol={(next) => setSymbols((was) => (sameCrumbs(was, next) ? was : next))}
            onChange={(text) => app.buffers.edit(key, text)}
            onCursor={(line, col, selected) => {
              if (app.activeTabId() === tabId(tab)) app.store.set({ cursor: { line, col, ...(selected && { selected }) } });
            }}
          />
      </>
    );
  }
  return (
    <div class="file-tab" data-editor={key}>
      <Crumbs path={tab.path} checkout={tab.checkout} symbols={symbols} />
      {body}
    </div>
  );
}

export function CompareTab({ tab }: { tab: FileTabOf<"compare"> }) {
  const { key, buffer } = useBuffer(tab);
  if (!buffer || buffer.status !== "ready") return <Loading text="Opening..." />;
  if (!buffer.disk) return <Placeholder>There is nothing left to compare.</Placeholder>;
  return (
    <div class="file-tab">
      <Changed tabKey={key} buffer={buffer} tab={tab} comparing />
      <Compare path={tab.path} left={buffer.disk.text ?? ""} right={buffer.text} />
    </div>
  );
}
