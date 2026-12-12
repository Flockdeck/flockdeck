import type { ComponentChildren } from "preact";
import { useEffect, useId, useRef } from "preact/hooks";
import { beside, focusable, opener, refocusWhenGone, usable } from "./opener.ts";

export function Banner(p: { tone: "info" | "warning" | "error"; title: string; children?: ComponentChildren }) {
  return (
    <div class={"banner banner-" + p.tone} role={p.tone === "error" ? "alert" : "status"}>
      <span class="banner-title">{p.title}</span>
      {p.children}
    </div>
  );
}

export function Card(p: { tone?: "waiting" | "error"; children: ComponentChildren }) {
  return <div class={p.tone ? "card card-" + p.tone : "card"}>{p.children}</div>;
}

export { focusable };

/**
 * Where a Tab press inside a modal dialog must go to keep focus in it: the
 * element to focus, "none" when the dialog has nothing to focus (Tab is
 * swallowed), or undefined when the browser's own move stays inside.
 */
export function tabTarget<T>(items: T[], active: unknown, root: unknown, shift: boolean): T | "none" | undefined {
  const first = items[0];
  const last = items[items.length - 1];
  if (first === undefined || last === undefined) return "none";
  if (shift && (active === first || active === root || !items.includes(active as T))) return last;
  if (!shift && (active === last || !items.includes(active as T))) return first;
  return undefined;
}

/** Keeps a Tab press inside root. Call it from the dialog's keydown handler. */
export function trapTab(e: KeyboardEvent, root: HTMLElement | null): void {
  if (e.key !== "Tab" || !root) return;
  const target = tabTarget([...root.querySelectorAll<HTMLElement>(focusable)], document.activeElement, root, e.shiftKey);
  if (target === undefined) return;
  e.preventDefault();
  if (target !== "none") target.focus();
}

/**
 * A modal dialog. Focus is trapped in it, Esc cancels, and focus returns to
 * whatever had it before, or, when what it did removed that, to a control
 * next to where it was. Set initialFocus on Cancel in a destructive dialog.
 */
/** wide: for a table, such as the devices list. */
export function Dialog(p: { title: string; onCancel: () => void; actions: ComponentChildren; children: ComponentChildren; wide?: boolean }) {
  const id = useId();
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const back = opener();
    const el = box.current;
    const near = back ? beside(back, el) : [];
    (el?.querySelector<HTMLElement>("[data-initial-focus]") ?? [...(el?.querySelectorAll<HTMLElement>(focusable) ?? [])].find(usable) ?? el)?.focus();
    return () => {
      back?.focus();
      // A frame later, so that a caller that says where the focus goes is first.
      if (back) requestAnimationFrame(() => refocusWhenGone(back, ...near));
    };
  }, []);
  // A focused button that turns busy loses the focus to the page, where Tab
  // and Esc no longer reach the dialog.
  useEffect(() => {
    if (document.activeElement === document.body) box.current?.focus();
  });

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.stopPropagation();
      p.onCancel();
      return;
    }
    trapTab(e, box.current);
  };

  return (
    // A press on the scrim must not move focus out of the dialog.
    <div class="scrim" onMouseDown={(e) => e.target === e.currentTarget && e.preventDefault()}>
      <div class={p.wide ? "dialog dialog-wide" : "dialog"} role="dialog" aria-modal="true" aria-labelledby={id} tabIndex={-1} ref={box} onKeyDown={onKeyDown}>
        <h2 id={id}>{p.title}</h2>
        {p.children}
        <div class="dialog-actions">{p.actions}</div>
      </div>
    </div>
  );
}
