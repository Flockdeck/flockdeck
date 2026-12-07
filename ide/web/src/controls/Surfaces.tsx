import type { ComponentChildren } from "preact";
import { useEffect, useId, useRef } from "preact/hooks";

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

const focusable = 'button:enabled, input:enabled, select:enabled, textarea:enabled, a[href], [tabindex]:not([tabindex="-1"])';

/**
 * A modal dialog. Focus is trapped in it, Esc cancels, and focus returns to
 * whatever had it before. Set initialFocus on Cancel in a destructive dialog.
 */
export function Dialog(p: { title: string; onCancel: () => void; actions: ComponentChildren; children: ComponentChildren }) {
  const id = useId();
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const opener = document.activeElement as HTMLElement | null;
    const el = box.current;
    (el?.querySelector<HTMLElement>("[data-initial-focus]") ?? el?.querySelector<HTMLElement>(focusable) ?? el)?.focus();
    return () => opener?.focus();
  }, []);

  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.stopPropagation();
      p.onCancel();
      return;
    }
    if (e.key !== "Tab" || !box.current) return;
    const items = box.current.querySelectorAll<HTMLElement>(focusable);
    const first = items[0];
    const last = items[items.length - 1];
    if (!first || !last) {
      e.preventDefault();
    } else if (e.shiftKey && (document.activeElement === first || document.activeElement === box.current)) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault();
      first.focus();
    }
  };

  return (
    // A press on the scrim must not move focus out of the dialog.
    <div class="scrim" onMouseDown={(e) => e.target === e.currentTarget && e.preventDefault()}>
      <div class="dialog" role="dialog" aria-modal="true" aria-labelledby={id} tabIndex={-1} ref={box} onKeyDown={onKeyDown}>
        <h2 id={id}>{p.title}</h2>
        {p.children}
        <div class="dialog-actions">{p.actions}</div>
      </div>
    </div>
  );
}
