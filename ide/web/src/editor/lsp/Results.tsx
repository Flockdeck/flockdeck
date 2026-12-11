// The dock's Find usages, Problems, TODO and Bookmarks views, and the status bar's language items.
import type { ComponentChildren } from "preact";
import { Tab } from "../../controls/index.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { useStore } from "../../app/store.ts";
import { errorCounts, languageName } from "./model.ts";
import { plural, visible } from "../../app/text.ts";
import { TodoView } from "../../todo/TodoView.tsx";
import { BookmarksView } from "../../nav/BookmarksView.tsx";
import { HierarchyView } from "./Hierarchy.tsx";
import { ProblemsView } from "./Problems.tsx";
import { DockHead } from "../../app/DockHead.tsx";

function Row(p: { path: string; checkout: string; line: number; col: number; text: string; external?: boolean }) {
  const app = useApp();
  const label = `${visible(p.path)}:${p.line + 1}`;
  return (
    <button
      type="button"
      class="lsp-row"
      disabled={p.external}
      onClick={() => app.open({ kind: "file", path: p.path, checkout: p.checkout, line: p.line + 1, col: p.col + 1 })}
    >
      <span class="muted">{label}</span>
      <span>{p.text}</span>
    </button>
  );
}

/** How the dock names each kind of place: one, and the list. */
const placeNames = { definitions: ["definition", "Definitions"], implementations: ["implementation", "Implementations"], typeDefinitions: ["type definition", "Type definitions"] } as const;

function useProblems() {
  const app = useApp();
  const { projectId = "", checkout } = useAppPick("projectId", "checkout");
  const { problems, usages, hierarchy, servers } = useStore(app.lsp.store);
  const mine = Object.values(problems)
    .filter((f) => f.ref.projectId === projectId && f.ref.checkout === checkout)
    .sort((a, b) => a.ref.path.localeCompare(b.ref.path));
  const count = mine.reduce((n, f) => n + f.list.filter((d) => d.severity <= 2).length, 0);
  const broken = Object.values(servers).filter((s) => s.projectId === projectId && (s.checkout ?? "") === checkout && s.state === "failed");
  return { count, usages, hierarchy, broken, counts: errorCounts(problems, projectId, checkout) };
}

export function ResultsDock(p: { children?: ComponentChildren }) {
  const app = useApp();
  const { dockView } = useAppPick("dockView");
  const { count, usages, hierarchy } = useProblems();
  const files = new Set(usages?.locations.map((l) => l.path)).size;
  const named = usages?.kind && placeNames[usages.kind];
  return (
    <section class="dock" aria-label="Results">
      {p.children}
      <DockHead title={dockView === "usages" ? (named ? named[1] : "Find usages") : dockView === "hierarchy" ? "Hierarchy" : dockView === "todo" ? "TODO" : dockView === "bookmarks" ? "Bookmarks" : "Problems"} hide="Hide results" terminal>
        <div class="tabs" role="tablist">
          {usages && (
            <Tab title={usages.query || (named ? named[1] : "Usages")} selected={dockView === "usages"} focusedGroup onSelect={() => app.store.set({ dockView: "usages" })} />
          )}
          {hierarchy && <Tab title="Hierarchy" selected={dockView === "hierarchy"} focusedGroup onSelect={() => app.store.set({ dockView: "hierarchy" })} />}
          <Tab title={`Problems ${count}`} selected={dockView === "problems"} focusedGroup onSelect={() => app.store.set({ dockView: "problems" })} />
          <Tab title="TODO" selected={dockView === "todo"} focusedGroup onSelect={() => app.store.set({ dockView: "todo" })} />
          <Tab title="Bookmarks" selected={dockView === "bookmarks"} focusedGroup onSelect={() => app.store.set({ dockView: "bookmarks" })} />
        </div>
      </DockHead>
      <div class="lsp-results">
        {dockView === "usages" && usages && (
          <>
            <div>
              <b>{usages.query}</b> {usages.truncated ? "first " : ""}
              {plural(usages.locations.length, named ? named[0] : "usage")} in {plural(files, "file")}
            </div>
            {usages.locations.map((l) => (
              <Row key={`${l.path}:${l.range.start.line}:${l.range.start.character}`} path={l.path} checkout={usages.checkout} line={l.range.start.line} col={l.range.start.character} text={l.preview} external={l.external} />
            ))}
          </>
        )}
        {dockView === "hierarchy" && <HierarchyView />}
        {dockView === "todo" && <TodoView />}
        {dockView === "bookmarks" && <BookmarksView />}
        {dockView === "problems" && <ProblemsView />}
      </div>
    </section>
  );
}

export function LanguageStatus() {
  const app = useApp();
  const { counts, broken } = useProblems();
  return (
    <>
      {broken.map((s) => (
        <button key={`${s.server}:${s.projectId}`} type="button" class="status-item is-bad" title={s.message} onClick={() => void app.attempt(() => app.lsp.restart(s))}>
          {s.server} stopped. Restart
        </button>
      ))}
      {counts.map((c) => (
        <button key={c.language} type="button" class="status-item" onClick={() => app.showDock("problems")}>
          {languageName(c.language)}: {plural(c.errors, "error")}
        </button>
      ))}
    </>
  );
}
