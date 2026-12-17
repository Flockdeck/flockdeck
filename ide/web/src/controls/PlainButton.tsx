// A button's look, and a button with nothing but a click: small enough for
// the entry, where a view that did not load offers to try again. Button has
// the rest (reasons, busy labels, hints).
import type { ComponentChildren } from "preact";

const classes = {
  primary: "btn btn-primary",
  secondary: "btn",
  danger: "btn btn-danger",
  "primary-danger": "btn btn-primary btn-danger",
  link: "btn btn-link",
};

export type ButtonVariant = keyof typeof classes;

/** The class of a button of variant, small or not. */
export const buttonClass = (variant: ButtonVariant = "secondary", small?: boolean) => classes[variant] + (small ? " btn-small" : "");

export function PlainButton(p: { small?: boolean; onClick: () => void; children: ComponentChildren }) {
  return (
    <button type="button" class={buttonClass("secondary", p.small)} onClick={p.onClick}>
      {p.children}
    </button>
  );
}
