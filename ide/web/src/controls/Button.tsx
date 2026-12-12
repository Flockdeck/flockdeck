import type { ComponentChildren } from "preact";
import { useId } from "preact/hooks";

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
  /** What the button does, shown on hover while it can be used. */
  hint?: string;
  children: ComponentChildren;
}

const classes = {
  primary: "btn btn-primary",
  secondary: "btn",
  danger: "btn btn-danger",
  "primary-danger": "btn btn-primary btn-danger",
  link: "btn btn-link",
};

/**
 * A disabled button stays in the Tab order, marked aria-disabled, so the
 * keyboard reaches it and a screen reader reads its reason, which is its
 * description. A click, Enter or Space on it does nothing, and in a form it
 * submits nothing.
 */
export function Button(p: ButtonProps) {
  const why = useId();
  const off = p.disabled || p.disabledReason !== undefined || p.busyLabel !== undefined;
  return (
    <>
      <button
        type={p.submit ? "submit" : "button"}
        class={classes[p.variant ?? "secondary"] + (p.small ? " btn-small" : "")}
        aria-disabled={off ? "true" : undefined}
        aria-describedby={p.disabledReason ? why : undefined}
        title={p.disabledReason ?? p.hint}
        aria-busy={p.busyLabel !== undefined ? true : undefined}
        aria-pressed={p.pressed}
        aria-label={p.label}
        data-initial-focus={p.initialFocus}
        onClick={(e) => {
          if (off) e.preventDefault();
          else p.onClick?.();
        }}
      >
        {p.busyLabel ?? p.children}
      </button>
      {p.disabledReason && (
        <span id={why} hidden>
          {p.disabledReason}
        </span>
      )}
    </>
  );
}
