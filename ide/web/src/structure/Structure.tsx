// The Structure tool window: the open file's symbols as a tree. It marks the
// symbol at the caret, and picking one goes to it.
import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { Announce, Placeholder, TreeRow } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { ToolHeader } from "../dock/ToolHeader.tsx";
import { plural } from "../app/text.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { useLoad } from "../app/load.ts";
import { useCurrent, useSelect } from "../app/store.ts";
import { memo } from "../app/memo.ts";
import { arrowFocus, treeKey } from "../app/arrows.ts";
import { useRoving } from "../app/roving.ts";
import { fileKey, type FileRef } from "../files/buffers.ts";
import { hasServer } from "../editor/lsp/model.ts";
import { caretRow, filterRows, holderText, symbolsAt, treeRows, type SymbolRow } from "./model.ts";
import { ownerOnly } from "../devices/model.ts";
import { ReadFailed } from "../app/ReadFailed.tsx";

// How long typing pauses before the structure is read again.
const typingPause = 600;

export function StructureTool() {
  const app = useApp();
  useAppPick("conn", "projectId", "layout");
  const tab = app.activeTab();
  const body = () => {
    if (tab?.kind !== "file") return <Placeholder>Open a file to see its structure.</Placeholder>;
    if (!hasServer(tab.path)) return <Placeholder>No language server reads this file.</Placeholder>;
    if (app.watchOnly) return <Placeholder>{ownerOnly}.</Placeholder>;
    const ref = app.fileRef(tab);
    return <FileStructure key={fileKey(ref)} file={ref} />;
  };
  return (
    <>
      <ToolHeader title="Structure" />
      {body()}
    </>
  );
}

/**
 * The file's text as it was when typing last paused. Each keystroke only
 * restarts a timer: the view is drawn again once the pause ends.
 */
function useSettledText(key: string): string | undefined {
  const buffers = useApp().buffers.store;
  const textNow = () => buffers.get().all[key]?.text;
  const [settled, setSettled] = useState(textNow);
  useEffect(() => {
    let seen = textNow();
    let timer: ReturnType<typeof setTimeout> | undefined;
    const off = buffers.subscribe(() => {
      const text = textNow();
      if (text === seen) return;
      seen = text;
      clearTimeout(timer);
      timer = setTimeout(() => setSettled(text), typingPause);
    });
    return () => {
      off();
      clearTimeout(timer);
    };
  }, [key]);
  return settled;
}

function FileStructure(p: { file: FileRef }) {
  const app = useApp();
  const key = fileKey(p.file);
  const settled = useSettledText(key);
  const loaded = useLoad(() => app.desk.lsp.structure(p.file), [key, settled]);
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(new Set());
  const [filter, setFilter] = useState("");
  const body = useRef<HTMLDivElement>(null);
  useRoving(body, ".tree-row");

  const symbols = loaded.value?.symbols ?? [];
  const rows = useMemo(() => (filter.trim() ? filterRows(symbols, filter) : treeRows(symbols, collapsed)), [symbols, filter, collapsed]);
  // The caret's row, not the caret: most caret moves and keystrokes stay in one symbol.
  const at = useSelect(app.store, (st) => st.cursor && caretRow(rows, symbolsAt(symbols, { line: st.cursor.line - 1, character: st.cursor.col - 1 })));

  // Follows the caret: its symbol's row is kept in sight.
  useEffect(() => {
    body.current?.querySelector(`[data-path="${at}"]`)?.scrollIntoView?.({ block: "nearest" });
  }, [at]);

  const go = (r: SymbolRow) => {
    const s = r.symbol.selection.start;
    app.open({ kind: "file", path: p.file.path, checkout: p.file.checkout, line: s.line + 1, col: s.character + 1 });
  };
  const toggle = (id: string) =>
    setCollapsed((was) => {
      const next = new Set(was);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  const rowElements = () => [...(body.current?.querySelectorAll<HTMLElement>(".tree-row") ?? [])];

  const keyDown = (e: KeyboardEvent, r: SymbolRow) => {
    const parent = !filter.trim() && !!r.symbol.children?.length;
    const move = treeKey(e.key, { dir: parent, expanded: parent && !collapsed.has(r.id) });
    if (!move || move === "rename" || move === "delete") return;
    e.preventDefault();
    const row = e.currentTarget as HTMLElement;
    const all = rowElements();
    if (move === "next" || move === "previous") {
      // Up from the first row goes back to the filter.
      if (!arrowFocus(move === "next" ? "ArrowDown" : "ArrowUp", all, row) && move === "previous") body.current?.parentElement?.querySelector("input")?.focus();
    } else if (move === "first") all[0]?.focus();
    else if (move === "last") all.at(-1)?.focus();
    else if (move === "expand" || move === "collapse") toggle(r.id);
    else if (move === "parent") all.find((el) => el.dataset.path === r.id.slice(0, r.id.lastIndexOf("/")))?.focus();
  };

  // The rows' handlers, the same object across redraws so that a row whose
  // own props did not change is not drawn again: a caret move changes two.
  const on = useCurrent<RowHandlers>({ go, toggle, keyDown });

  const filterKey = (e: KeyboardEvent) => {
    if (e.key === "ArrowDown") {
      e.preventDefault();
      (rowElements().find((el) => el.dataset.path === at) ?? rowElements()[0])?.focus();
    } else if (e.key === "Enter" && rows[0]) {
      e.preventDefault();
      go(rows[0]);
    } else if (e.key === "Escape" && filter) {
      e.preventDefault();
      e.stopPropagation();
      setFilter("");
    }
  };

  return (
    <>
      <div class="tool-bar">
        <input
          class="input"
          type="search"
          aria-label="Filter symbols"
          placeholder="Filter symbols"
          value={filter}
          onInput={(e) => setFilter(e.currentTarget.value)}
          onKeyDown={filterKey}
        />
      </div>
      <Announce text={filter.trim() && loaded.value ? (rows.length ? `${plural(rows.length, "symbol")} match.` : "No symbols match.") : ""} />
      <div class="tool-body" role="tree" aria-label="Structure" ref={body}>
        <ReadFailed load={loaded} />
        {!loaded.value && !loaded.error && <Loading text="Reading the file's structure..." load={loaded} />}
        {loaded.value && rows.length === 0 && (
          <Placeholder action={filter.trim() ? { label: "Clear filter", run: () => setFilter("") } : undefined}>
            {filter.trim() ? "No symbols match." : "The language server reports no symbols in this file."}
          </Placeholder>
        )}
        {loaded.value?.truncated && <Placeholder>Not all of this file's symbols are shown.</Placeholder>}
        {rows.map((r) => {
          const parent = !filter.trim() && !!r.symbol.children?.length;
          return <SymbolLine key={r.id} row={r} parent={parent} open={parent && !collapsed.has(r.id)} at={r.id === at} filtering={!!filter.trim()} on={on} />;
        })}
      </div>
    </>
  );
}

interface RowHandlers {
  go(r: SymbolRow): void;
  toggle(id: string): void;
  keyDown(e: KeyboardEvent, r: SymbolRow): void;
}

/** One symbol's row. Drawn again only when its own props change. */
const SymbolLine = memo(function SymbolLine(p: { row: SymbolRow; parent: boolean; open: boolean; at: boolean; filtering: boolean; on: { current: RowHandlers } }) {
  const r = p.row;
  return (
    <TreeRow depth={r.depth} path={r.id} selected={p.at} expanded={p.parent ? p.open : undefined} onKeyDown={(e) => p.on.current.keyDown(e, r)} onClick={() => p.on.current.go(r)}>
      <span class="twist" aria-hidden="true" onClick={p.parent ? (e) => (e.stopPropagation(), p.on.current.toggle(r.id)) : undefined}>
        {p.parent ? (p.open ? "▾" : "▸") : ""}
      </span>
      <span class="tree-name ellipsis">{r.symbol.name}</span>
      <span class="muted ellipsis">
        {" "}
        {[p.filtering && holderText(r.holders), r.symbol.detail || r.symbol.kind].filter(Boolean).join(" · ")}
      </span>
    </TreeRow>
  );
});
