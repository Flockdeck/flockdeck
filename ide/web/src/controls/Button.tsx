import type { ComponentChildren } from "preact";

export interface ButtonProps {
  variant?: "primary" | "secondary" | "danger" | "primary-danger" | "link";
  small?: boolean;
  /** Why the button cannot be used. Setting it disables the button. */
  disabledReason?: string;
  /** The label while the action runs, such as "Fetching...". Setting it disables the button. */
  busyLabel?: string;
  onClick?: () => void;
  /** Disabled with no reason to show. */
  disabled?: boolean;
  /** Sends the form it is in. */
  submit?: boolean;
  /** Takes the focus when the dialog holding it opens. */
  initialFocus?: boolean;
  /** One of a set of choices, and whether it is the one chosen. */
  pressed?: boolean;
  /**
   * The name a screen reader says, when the text alone does not say which one
   * of several alike it is ("Remove desk-2" for a row's "Remove"). It starts
   * with the text, so that speech input can still name the button by it.
   */
  label?: string;
  children: ComponentChildren;
}

const classes = {
  primary: "btn btn-primary",
  secondary: "btn",
  danger: "btn btn-danger",
  "primary-danger": "btn btn-primary btn-danger",
  link: "btn btn-link",
};

export function Button(p: ButtonProps) {
  return (
    <button
      type={p.submit ? "submit" : "button"}
      class={classes[p.variant ?? "secondary"] + (p.small ? " btn-small" : "")}
      disabled={p.disabled || p.disabledReason !== undefined || p.busyLabel !== undefined}
      title={p.disabledReason}
      aria-busy={p.busyLabel !== undefined ? true : undefined}
      aria-pressed={p.pressed}
      aria-label={p.label}
      data-initial-focus={p.initialFocus}
      onClick={p.onClick}
    >
      {p.busyLabel ?? p.children}
    </button>
  );
}
