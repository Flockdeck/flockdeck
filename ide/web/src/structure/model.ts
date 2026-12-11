// A file's structure as rows: the symbols its language server reports, by
// what holds what, or flat when filtered by name.
import type { LSPDocumentSymbol, LSPPosition } from "../../../proto/ts/proto.ts";

export interface SymbolRow {
  /** The symbol's place in the tree: indexes joined by "/", as "0/2". */
  id: string;
  symbol: LSPDocumentSymbol;
  depth: number;
  /** The names of what holds it, outermost first. Shown when filtered. */
  holders: string[];
}

const before = (a: LSPPosition, b: LSPPosition) => a.line < b.line || (a.line === b.line && a.character < b.character);

const holds = (s: LSPDocumentSymbol, at: LSPPosition) => !before(at, s.range.start) && !before(s.range.end, at);

/** The ids of the symbols that hold a place, outermost first. */
export function symbolsAt(list: LSPDocumentSymbol[], at: LSPPosition, prefix = ""): string[] {
  const i = list.findIndex((s) => holds(s, at));
  if (i < 0) return [];
  const id = prefix + i;
  return [id, ...symbolsAt(list[i]!.children ?? [], at, id + "/")];
}

/** The rows shown: every symbol, and the children of those not collapsed. */
export function treeRows(list: LSPDocumentSymbol[], collapsed: ReadonlySet<string>): SymbolRow[] {
  const out: SymbolRow[] = [];
  const walk = (items: LSPDocumentSymbol[], prefix: string, holders: string[]) =>
    items.forEach((symbol, i) => {
      const id = prefix + i;
      out.push({ id, symbol, depth: holders.length, holders });
      if (symbol.children && !collapsed.has(id)) walk(symbol.children, id + "/", [...holders, symbol.name]);
    });
  walk(list, "", []);
  return out;
}

/** The most of a filtered row's holders shown, in characters. */
export const maxHolderText = 200;

/**
 * What holds a filtered row, as "Outer.Inner", innermost kept. A server can
 * nest symbols thousands deep, and every row naming all of them would be
 * more text than the page can hold, so the outer ones give way to "...".
 */
export function holderText(holders: string[]): string {
  const all = holders.join(".");
  if (all.length <= maxHolderText) return all;
  // Innermost first, while there is room for them and the "...".
  let text = "";
  for (let i = holders.length - 1; i >= 0; i--) {
    const next = text ? `${holders[i]}.${text}` : holders[i]!;
    if (next.length > maxHolderText - 3) break;
    text = next;
  }
  return `...${text || holders.at(-1)!.slice(-(maxHolderText - 3))}`;
}

/** The symbols whose names hold query, ignoring case, in order and flat. */
export function filterRows(list: LSPDocumentSymbol[], query: string): SymbolRow[] {
  const q = query.trim().toLowerCase();
  return treeRows(list, new Set())
    .filter((r) => r.symbol.name.toLowerCase().includes(q))
    .map((r) => ({ ...r, depth: 0 }));
}

/** The row to mark for the caret: its innermost symbol, or the nearest shown symbol that holds it. */
export function caretRow(rows: SymbolRow[], at: string[]): string | undefined {
  const shown = new Set(rows.map((r) => r.id));
  return at.findLast((id) => shown.has(id));
}
