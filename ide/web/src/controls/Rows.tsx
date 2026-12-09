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

/** Whether a key press or mouse press on a tab asks to close it: Delete, or the middle button. */
export function closesTab(e: { key?: string; button?: number }): boolean {
  return e.key === "Delete" || e.button === 1;
}

/**
 * One tab of a tab strip. The x is for the mouse. A tablist may own only tabs,
 * so the x is hidden from assistive technology and out of the Tab order, and
 * the keyboard closes the focused tab with Delete (the menu key has Close too).
 * A middle click closes it as well.
 */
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
      <button
        type="button"
        role="tab"
        aria-selected={p.selected}
        aria-keyshortcuts={p.onClose ? "Delete" : undefined}
        onClick={p.onSelect}
        onKeyDown={(e) => {
          if (!p.onClose || !closesTab(e)) return;
          e.preventDefault();
          p.onClose();
        }}
        onAuxClick={(e) => {
          if (!p.onClose || !closesTab(e)) return;
          e.preventDefault();
          p.onClose();
        }}
      >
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
        <button type="button" aria-hidden="true" tabIndex={-1} onClick={p.onClose}>
          ×
        </button>
      )}
    </div>
  );
}
