// The dock's Find usages, Problems, TODO and Bookmarks views, and the status bar's language items.
import { Tab } from "../../controls/index.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { useSelect, useStore } from "../../app/store.ts";
import { errorCounts, languageName } from "./model.ts";
import { plural, visible } from "../../app/text.ts";
import { TodoView } from "../../todo/TodoView.tsx";
import { BookmarksView } from "../../nav/BookmarksView.tsx";
import { HierarchyView } from "./Hierarchy.tsx";
import { ProblemsView } from "./Problems.tsx";
import { DockHead } from "../../app/DockHead.tsx";
import { locationTab } from "../../app/layout.ts";
import type { LSPLocation } from "../../../../proto/ts/proto.ts";

function Row(p: { at: LSPLocation; checkout: string }) {
  const app = useApp();
  const label = `${visible(p.at.path)}:${p.at.range.start.line + 1}`;
  return (
    <button type="button" class="lsp-row" onClick={() => app.open(locationTab(p.at, p.checkout))}>
      <span class="muted">{label}</span>
      <span>{p.at.preview}</span>
    </button>
  );
}

/** How the dock names each kind of place: one, and the list. */
const placeNames = { definitions: ["definition", "Definitions"], implementations: ["implementation", "Implementations"], typeDefinitions: ["type definition", "Type definitions"] } as const;

function useProblems() {
  const app = useApp();
  const { projectId = "", checkout } = useAppPick("projectId", "checkout");
  const { problems, usages, hierarchy } = useStore(app.desk.lsp.store);
  const mine = Object.values(problems)
    .filter((f) => f.ref.projectId === projectId && f.ref.checkout === checkout)
    .sort((a, b) => a.ref.path.localeCompare(b.ref.path));
  const count = mine.reduce((n, f) => n + f.list.filter((d) => d.severity <= 2).length, 0);
  return { count, usages, hierarchy };
}

export function ResultsDock() {
  const app = useApp();
  const { dockView } = useAppPick("dockView");
  const { count, usages, hierarchy } = useProblems();
  const files = new Set(usages?.locations.map((l) => l.path)).size;
  const named = usages?.kind && placeNames[usages.kind];
  return (
    <section class="dock" aria-label="Results">
      <DockHead title={dockView === "usages" ? (named ? named[1] : "Find usages") : dockView === "hierarchy" ? "Hierarchy" : dockView === "todo" ? "TODO" : dockView === "bookmarks" ? "Bookmarks" : "Problems"} hide="Hide results" terminal>
        <div class="tabs" role="tablist" aria-label="Results">
          {usages && (
            <Tab title={usages.query || (named ? named[1] : "Usages")} selected={dockView === "usages"} id="results-tab-usages" controls="results-panel" focusedGroup onSelect={() => app.store.set({ dockView: "usages" })} />
          )}
          {hierarchy && <Tab title="Hierarchy" selected={dockView === "hierarchy"} id="results-tab-hierarchy" controls="results-panel" focusedGroup onSelect={() => app.store.set({ dockView: "hierarchy" })} />}
          <Tab title={`Problems ${count}`} selected={dockView === "problems"} id="results-tab-problems" controls="results-panel" focusedGroup onSelect={() => app.store.set({ dockView: "problems" })} />
          <Tab title="TODO" selected={dockView === "todo"} id="results-tab-todo" controls="results-panel" focusedGroup onSelect={() => app.store.set({ dockView: "todo" })} />
          <Tab title="Bookmarks" selected={dockView === "bookmarks"} id="results-tab-bookmarks" controls="results-panel" focusedGroup onSelect={() => app.store.set({ dockView: "bookmarks" })} />
        </div>
      </DockHead>
      <div class="lsp-results" id="results-panel" role="tabpanel" aria-labelledby={`results-tab-${dockView}`}>
        {dockView === "usages" && usages && (
          <>
            <div>
              <b>{usages.query}</b> {usages.truncated ? "first " : ""}
              {plural(usages.locations.length, named ? named[0] : "usage")} in {plural(files, "file")}
            </div>
            {usages.locations.map((l) => (
              <Row key={`${l.path}:${l.range.start.line}:${l.range.start.character}`} at={l} checkout={usages.checkout} />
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

// The status bar is always on screen and diagnostics come with each edit, so
// it is drawn again only when what it says changes.
const sameJSON = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);

export function LanguageStatus() {
  const app = useApp();
  const { projectId = "", checkout } = useAppPick("projectId", "checkout");
  const { counts, broken } = useSelect(
    app.desk.lsp.store,
    ({ problems, servers }) => ({
      counts: errorCounts(problems, projectId, checkout),
      broken: Object.values(servers).filter((s) => s.projectId === projectId && (s.checkout ?? "") === checkout && s.state === "failed"),
    }),
    sameJSON,
  );
  return (
    <>
      {broken.map((s) => (
        <button key={`${s.server}:${s.projectId}`} type="button" class="status-item is-bad" title={s.message} onClick={() => void app.attempt(() => app.desk.lsp.restart(s))}>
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
