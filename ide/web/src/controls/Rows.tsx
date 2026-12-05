import type { ComponentChildren } from "preact";

/** A file tree row. Indent is 10px and 12px more for each level. */
export function TreeRow(p: { depth: number; selected?: boolean; expanded?: boolean; onClick?: () => void; children: ComponentChildren }) {
  return (
    <button
      type="button"
      class={"row tree-row" + (p.selected ? " is-selected" : "")}
      style={{ paddingLeft: `${10 + 12 * p.depth}px` }}
      aria-expanded={p.expanded}
      aria-current={p.selected ? "true" : undefined}
      onClick={p.onClick}
    >
      {p.children}
    </button>
  );
}

/** A list row: a bold title and up to two muted lines. */
export function ListRow(p: { title: string; lines?: string[]; selected?: boolean; onClick?: () => void }) {
  return (
    <button
      type="button"
      class={"row list-row" + (p.selected ? " is-selected" : "")}
      aria-current={p.selected ? "true" : undefined}
      onClick={p.onClick}
    >
      <span class="list-title">{p.title}</span>
      {p.lines?.map((line, i) => (
        <span key={i} class="list-line">
          {line}
        </span>
      ))}
    </button>
  );
}

/** What a list or tree shows while it loads or when it is empty. */
export function Placeholder(p: { children: ComponentChildren }) {
  return <div class="placeholder">{p.children}</div>;
}

/** One tab of a tab strip. Selecting it and closing it are separate buttons. */
export function Tab(p: {
  title: string;
  selected: boolean;
  /** Whether the tab's editor group has the focus. */
  focusedGroup?: boolean;
  waiting?: boolean;
  onSelect?: () => void;
  onClose?: () => void;
}) {
  const edge = p.waiting ? " tab-waiting" : !p.selected ? "" : p.focusedGroup ? " tab-focused" : " tab-other";
  return (
    <div class={"tab" + edge} role="presentation">
      <button type="button" role="tab" aria-selected={p.selected} onClick={p.onSelect}>
        {p.waiting && <span class="tab-dot" aria-hidden="true" />}
        <span class="tab-title" title={p.title}>
          {p.title}
        </span>
        {p.waiting && (
          <>
            <span class="sr">, </span>
            <span class="tab-badge">waiting</span>
          </>
        )}
      </button>
      {p.onClose && (
        <button type="button" aria-label={"Close " + p.title} onClick={p.onClose}>
          ×
        </button>
      )}
    </div>
  );
}
