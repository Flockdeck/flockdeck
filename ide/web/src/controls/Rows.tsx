import type { ComponentChildren } from "preact";
import { Icon } from "./Icon.tsx";
import { Button } from "./Button.tsx";

/** A file tree row. Indent is 10px and 12px more for each level. */
export function TreeRow(p: {
  depth: number;
  selected?: boolean;
  expanded?: boolean;
  /** The row's path, so keys can find its parent's row. */
  path?: string;
  /**
   * Its place among the rows at its level, of how many, said by a screen
   * reader where the tree draws only the rows in sight.
   */
  place?: number;
  of?: number;
  onClick?: () => void;
  onKeyDown?: (e: KeyboardEvent) => void;
  children: ComponentChildren;
}) {
  // A treeitem, as the WAI-ARIA tree pattern has it: a button cannot take that
  // role, so Enter and Space choose it here. The tree it is in, with
  // useRoving, decides which row is the Tab stop.
  return (
    <div
      role="treeitem"
      tabIndex={-1}
      class={"row tree-row" + (p.selected ? " is-selected" : "")}
      style={{ paddingLeft: `${10 + 12 * p.depth}px` }}
      aria-level={p.depth + 1}
      aria-setsize={p.of}
      aria-posinset={p.place}
      aria-expanded={p.expanded}
      aria-selected={!!p.selected}
      data-path={p.path}
      onClick={p.onClick}
      onKeyDown={(e) => {
        p.onKeyDown?.(e);
        if (e.defaultPrevented || (e.key !== "Enter" && e.key !== " ")) return;
        e.preventDefault();
        p.onClick?.();
      }}
    >
      {p.children}
    </div>
  );
}

/** The dot after the name of a file with edits not saved, read as "unsaved". */
export function Unsaved(p: { unsaved?: boolean }) {
  if (!p.unsaved) return null;
  return (
    <>
      <span aria-hidden="true"> •</span>
      <span class="sr">, unsaved</span>
    </>
  );
}

/** Something that went wrong, said where it happened. */
export function ErrorText(p: { as?: "div" | "span" | "p"; children: ComponentChildren }) {
  const As = p.as ?? "div";
  return (
    <As class="field-error" role="alert">
      {p.children}
    </As>
  );
}

/**
 * Words only a screen reader hears, such as how many more results loaded.
 * Keep it on the page for as long as its view is, and change only its text: a
 * live region that arrives with its words already in it may not be read out.
 */
export function Announce(p: { text: string }) {
  return (
    <p class="sr" role="status">
      {p.text}
    </p>
  );
}

/**
 * Words shown and read out when they change, such as "Sent." after a test
 * notification. The region stays on the page while empty, out of the layout,
 * so the words are read when they arrive.
 */
export function Status(p: { text?: string; as?: "p" | "span" | "div"; class?: string }) {
  const As = p.as ?? "p";
  return (
    <As class={p.text ? p.class : "sr"} role="status">
      {p.text}
    </As>
  );
}

/** What a list or tree shows while it loads or when it is empty. */
export function Placeholder(p: { children: ComponentChildren; status?: boolean; action?: PlaceholderAction }) {
  return (
    <div class="placeholder" role={p.status ? "status" : undefined}>
      {p.children}
      {p.action && (
        <div class="actions">
          <Button small onClick={p.action.run}>
            {p.action.label}
          </Button>
        </div>
      )}
    </div>
  );
}

/** The one thing that fills an empty view, such as clearing the filter that emptied it. */
export type PlaceholderAction = { label: string; run: () => void };

/** A view with nothing to show: what is missing, and what to do about it. */
export function Empty(p: { title: string; children?: ComponentChildren }) {
  return (
    <div class="empty">
      <b>{p.title}</b>
      {p.children && <p class="muted">{p.children}</p>}
    </div>
  );
}

/**
 * A line of a tree that is not a file or folder, such as a note that a folder
 * lists only some of its entries. It is a treeitem at its level, as a tree's
 * children must be, so a screen reader reads it in place; it cannot be chosen
 * and the arrow keys pass it by.
 */
export function TreeNote(p: { depth: number; children: ComponentChildren }) {
  return (
    <div role="treeitem" aria-level={p.depth + 1} aria-disabled="true" class="placeholder tree-note" style={{ paddingLeft: `${10 + 12 * p.depth}px` }}>
      {p.children}
    </div>
  );
}

/** Whether a key press or mouse press on a tab asks to close it: Delete, or the middle button. */
export function closesTab(e: { key?: string; button?: number }): boolean {
  return e.key === "Delete" || e.button === 1;
}

/**
 * Where an arrow key moves among n tabs from the one at i: Left and Right
 * step and wrap, Home and End go to the ends. Undefined for any other key.
 */
function tabStep(key: string, i: number, n: number): number | undefined {
  if (n === 0) return undefined;
  if (key === "ArrowRight") return (i + 1) % n;
  if (key === "ArrowLeft") return (i - 1 + n) % n;
  if (key === "Home") return 0;
  if (key === "End") return n - 1;
  return undefined;
}

/**
 * One tab of a tab strip. The x is for the mouse. A tablist may own only tabs,
 * so the x is hidden from assistive technology and out of the Tab order, and
 * the keyboard closes the focused tab with Delete (the menu key has Close too).
 * A middle click closes it as well. Left, Right, Home and End move the focus
 * along the strip; Enter or Space selects.
 */
export function Tab(p: {
  title: string;
  /** What tells the tab from another of the same title, such as a file's folder. */
  hint?: string;
  /** The tab's full name, such as a file's path, shown on hover. */
  tooltip?: string;
  /** Pinned: kept by Close others and Close all, and without a close button. */
  pinned?: boolean;
  selected: boolean;
  /** Whether the tab's editor group has the focus. */
  focusedGroup?: boolean;
  waiting?: boolean;
  /** Edits not yet saved: a dot, and the words for a screen reader. */
  unsaved?: boolean;
  /** A file with merge conflicts, which its colour shows. */
  conflict?: boolean;
  /** The tab's id, which its panel is labelled by, and the panel's id. */
  id?: string;
  controls?: string;
  onSelect?: () => void;
  onClose?: () => void;
  onMenu?: (e: MouseEvent) => void;
}) {
  const edge = p.waiting ? " tab-waiting" : !p.selected ? "" : p.focusedGroup ? " tab-focused" : " tab-other";
  return (
    <div class={"tab" + edge} role="presentation" onContextMenu={p.onMenu}>
      <button
        type="button"
        role="tab"
        id={p.id}
        aria-controls={p.selected ? p.controls : undefined}
        aria-selected={p.selected}
        // One Tab stop for the strip, its selected tab; arrow keys move along it.
        tabIndex={p.selected ? 0 : -1}
        aria-keyshortcuts={p.onClose ? "Delete" : undefined}
        onClick={p.onSelect}
        onKeyDown={(e) => {
          const strip = e.currentTarget.closest('[role="tablist"]');
          const tabs = strip ? [...strip.querySelectorAll<HTMLElement>('[role="tab"]')] : [];
          const to = tabStep(e.key, tabs.indexOf(e.currentTarget), tabs.length);
          if (to !== undefined) {
            e.preventDefault();
            tabs[to]?.focus();
            return;
          }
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
        <span class="tab-title" title={p.tooltip ?? p.title}>
          {p.title}
        </span>
        <Unsaved unsaved={p.unsaved} />
        {p.conflict && <span class="sr">, conflict</span>}
        {p.pinned && (
          <>
            <span class="sr">, pinned</span>
            <Icon name="pin" />
          </>
        )}
        {p.hint && (
          <>
            <span class="sr">, </span>
            <span class="tab-hint">{p.hint}</span>
          </>
        )}
        {p.waiting && (
          <>
            <span class="sr">, </span>
            <span class="tab-badge">waiting</span>
          </>
        )}
      </button>
      {p.onClose && !p.pinned && (
        <button type="button" aria-hidden="true" tabIndex={-1} onClick={p.onClose}>
          ×
        </button>
      )}
    </div>
  );
}
