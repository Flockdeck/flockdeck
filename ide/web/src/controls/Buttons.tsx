import type { ComponentChildren } from "preact";
import { Icon, type IconName } from "./Icon.tsx";

/** A toolbar chip. expanded is set on a chip that opens a popover: whether it is open. */
export function Chip(p: { remote?: boolean; disabled?: boolean; expanded?: boolean; onClick?: () => void; children: ComponentChildren }) {
  return (
    <button
      type="button"
      class={p.remote ? "chip chip-remote" : "chip"}
      disabled={p.disabled}
      aria-haspopup={p.expanded === undefined ? undefined : "dialog"}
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
  onClick?: () => void;
}) {
  const label = p.name + (p.shortcut ? ` (${p.shortcut})` : "");
  return (
    <button
      type="button"
      class="stripe"
      title={label}
      aria-label={p.badge ? `${label}, ${p.badge}` : label}
      aria-pressed={p.active ?? false}
      disabled={p.disabled}
      onClick={p.onClick}
    >
      <Icon name={p.icon} />
      {p.badge ? <span class="badge">{p.badge}</span> : null}
    </button>
  );
}
