// The dock's Find usages, Problems and TODO views, and the status bar's language items.
import type { ComponentChildren } from "preact";
import { Button, Placeholder, Tab } from "../../controls/index.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { useStore } from "../../app/store.ts";
import { errorCounts, languageName } from "./model.ts";
import { fileKey } from "../../files/buffers.ts";
import { plural } from "../../app/text.ts";
import { TodoView } from "../../todo/TodoView.tsx";
import { HierarchyView } from "./Hierarchy.tsx";

function Row(p: { path: string; checkout: string; line: number; col: number; text: string; external?: boolean }) {
  const app = useApp();
  const label = `${p.path}:${p.line + 1}`;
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
  return { mine, count, usages, hierarchy, broken, counts: errorCounts(problems, projectId, checkout) };
}

export function ResultsDock(p: { children?: ComponentChildren }) {
  const app = useApp();
  const { dockView } = useAppPick("dockView");
  const { mine, count, usages, hierarchy } = useProblems();
  const files = new Set(usages?.locations.map((l) => l.path)).size;
  const named = usages?.kind && placeNames[usages.kind];
  return (
    <section class="dock" aria-label="Results">
      {p.children}
      <div class="dock-head">
        <h2>{dockView === "usages" ? (named ? named[1] : "Find usages") : dockView === "hierarchy" ? "Hierarchy" : dockView === "todo" ? "TODO" : "Problems"}</h2>
        <div class="tabs" role="tablist">
          {usages && (
            <Tab title={usages.query || (named ? named[1] : "Usages")} selected={dockView === "usages"} focusedGroup onSelect={() => app.store.set({ dockView: "usages" })} />
          )}
          {hierarchy && <Tab title="Hierarchy" selected={dockView === "hierarchy"} focusedGroup onSelect={() => app.store.set({ dockView: "hierarchy" })} />}
          <Tab title={`Problems ${count}`} selected={dockView === "problems"} focusedGroup onSelect={() => app.store.set({ dockView: "problems" })} />
          <Tab title="TODO" selected={dockView === "todo"} focusedGroup onSelect={() => app.store.set({ dockView: "todo" })} />
        </div>
        <Button small variant="link" onClick={() => app.store.set({ dockView: "terminal" })}>
          Terminal
        </Button>
        <span class="grow" />
        <button type="button" class="icon-btn" aria-label="Hide results" onClick={() => app.setSizes({ dockOpen: false })}>
          ×
        </button>
      </div>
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
        {dockView === "problems" && count === 0 && <Placeholder>No problems</Placeholder>}
        {dockView === "problems" &&
          mine.flatMap((f) =>
            f.list
              .filter((d) => d.severity <= 2)
              .map((d) => <Row key={`${fileKey(f.ref)}:${d.range.start.line}:${d.range.start.character}:${d.message}`} path={f.ref.path} checkout={f.ref.checkout} line={d.range.start.line} col={d.range.start.character} text={d.message} />),
          )}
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
        <button key={c.language} type="button" class="status-item" onClick={() => app.showResults("problems")}>
          {languageName(c.language)}: {plural(c.errors, "error")}
        </button>
      ))}
    </>
  );
}
