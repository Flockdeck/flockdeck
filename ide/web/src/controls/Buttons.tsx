import { useId } from "preact/hooks";
import type { ComponentChildren } from "preact";
import { Icon, type IconName } from "./Icon.tsx";

/**
 * A toolbar chip. expanded is set on a chip that opens a popover: whether it
 * is open. disabledReason disables it and says why; title names in full what
 * the chip may cut short.
 */
export function Chip(p: {
  remote?: boolean;
  disabledReason?: string;
  title?: string;
  /** The name a screen reader says, when the text alone does not say what the chip is. */
  label?: string;
  expanded?: boolean;
  /** It opens a menu. */
  menu?: boolean;
  onClick?: () => void;
  children: ComponentChildren;
}) {
  return (
    <button
      type="button"
      class={p.remote ? "chip chip-remote" : "chip"}
      disabled={p.disabledReason !== undefined}
      title={p.disabledReason ?? p.title}
      aria-label={p.label}
      aria-haspopup={p.menu ? "menu" : p.expanded === undefined ? undefined : "dialog"}
      aria-expanded={p.expanded}
      onClick={p.onClick}
    >
      {p.children}
    </button>
  );
}

/** An icon button of the tool stripe. Its name and shortcut label it. */
export function StripeButton(p: {
  icon: IconName;
  name: string;
  shortcut?: string;
  active?: boolean;
  badge?: number;
  disabled?: boolean;
  /** Why it does nothing now, such as no project being open: it stays reachable, and says so. */
  disabledReason?: string;
  onClick?: () => void;
}) {
  const label = p.name + (p.shortcut ? ` (${p.shortcut})` : "");
  const why = useId();
  return (
    <button
      type="button"
      class="stripe"
      data-key={p.name}
      title={p.disabledReason ? `${label}: ${p.disabledReason}` : label}
      aria-label={p.badge ? `${label}, ${p.badge}` : label}
      aria-pressed={p.active ?? false}
      aria-disabled={p.disabledReason ? "true" : undefined}
      aria-describedby={p.disabledReason ? why : undefined}
      disabled={p.disabled}
      onClick={() => !p.disabledReason && p.onClick?.()}
    >
      {p.disabledReason && (
        <span id={why} hidden>
          {p.disabledReason}
        </span>
      )}
      <Icon name={p.icon} />
      {p.badge ? <span class="badge">{p.badge}</span> : null}
    </button>
  );
}
