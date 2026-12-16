import { steady } from "../app/steady.ts";
import type { ComponentChildren } from "preact";
import { useEffect, useId, useState } from "preact/hooks";

export interface ButtonProps {
  variant?: "primary" | "secondary" | "danger" | "primary-danger" | "link";
  small?: boolean;
  /** Why the button cannot be used. Setting it disables the button. */
  disabledReason?: string;
  /**
   * The label while the action runs, such as "Fetching...". Setting it
   * disables the button. After stillAfter it counts the seconds, so a slow
   * action shows it is still going.
   */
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
  /**
   * The key that does the same, as written on screen. Its name says it and
   * hover shows it, "Next conflict (Ctrl+F7)", as the tool stripe's buttons do.
   */
  shortcut?: string;
  children: ComponentChildren;
}

/** The text of children made of text and numbers, for a name to start with. */
const textOf = (c: ComponentChildren): string => (typeof c === "string" || typeof c === "number" ? String(c) : Array.isArray(c) ? c.map(textOf).join("") : "");

const classes = {
  primary: "btn btn-primary",
  secondary: "btn",
  danger: "btn btn-danger",
  "primary-danger": "btn btn-primary btn-danger",
  link: "btn btn-link",
};

/** How long an action runs before its button counts the seconds, in ms. */
export const stillAfter = 5000;

/** The seconds since busy started, once past stillAfter, or undefined. */
function useStillGoing(busy: boolean): number | undefined {
  const [seconds, setSeconds] = useState<number>();
  useEffect(() => {
    if (!busy) return;
    const from = steady();
    let tick: ReturnType<typeof setInterval> | undefined;
    const late = setTimeout(() => {
      const count = () => setSeconds(Math.floor((steady() - from) / 1000));
      count();
      tick = setInterval(count, 1000);
    }, stillAfter);
    return () => {
      clearTimeout(late);
      clearInterval(tick);
      setSeconds(undefined);
    };
  }, [busy]);
  return seconds;
}

/**
 * A disabled button stays in the Tab order, marked aria-disabled, so the
 * keyboard reaches it and a screen reader reads its reason, which is its
 * description. A click, Enter or Space on it does nothing, and in a form it
 * submits nothing.
 */
export function Button(p: ButtonProps) {
  const why = useId();
  const off = p.disabled || p.disabledReason !== undefined || p.busyLabel !== undefined;
  const still = useStillGoing(p.busyLabel !== undefined);
  const label = p.shortcut ? `${p.label ?? textOf(p.children)} (${p.shortcut})` : p.label;
  return (
    <>
      <button
        type={p.submit ? "submit" : "button"}
        class={classes[p.variant ?? "secondary"] + (p.small ? " btn-small" : "")}
        aria-disabled={off ? "true" : undefined}
        aria-describedby={p.disabledReason ? why : undefined}
        title={p.disabledReason ?? (p.shortcut ? (p.hint ? `${p.hint} (${p.shortcut})` : label) : p.hint)}
        aria-busy={p.busyLabel !== undefined ? true : undefined}
        aria-pressed={p.pressed}
        aria-label={label}
        data-initial-focus={p.initialFocus}
        onClick={(e) => {
          if (off) e.preventDefault();
          else p.onClick?.();
        }}
      >
        {p.busyLabel === undefined ? p.children : still === undefined ? p.busyLabel : `${p.busyLabel} ${still} s`}
      </button>
      {p.disabledReason && (
        <span id={why} hidden>
          {p.disabledReason}
        </span>
      )}
    </>
  );
}
