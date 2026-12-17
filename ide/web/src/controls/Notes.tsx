// What a view says when it has nothing to show, or something went wrong:
// small enough for the entry, where a view that did not load says so.
import type { ComponentChildren } from "preact";
import { PlainButton } from "./PlainButton.tsx";

/** Something that went wrong, said where it happened. */
export function ErrorText(p: { as?: "div" | "span" | "p"; children: ComponentChildren }) {
  const As = p.as ?? "div";
  return (
    <As class="field-error" role="alert">
      {p.children}
    </As>
  );
}

/** The one thing that fills an empty view, such as clearing the filter that emptied it. */
export type PlaceholderAction = { label: string; run: () => void };

/** What a list or tree shows while it loads or when it is empty. */
export function Placeholder(p: { children: ComponentChildren; status?: boolean; action?: PlaceholderAction }) {
  return (
    <div class="placeholder" role={p.status ? "status" : undefined}>
      {p.children}
      {p.action && (
        <div class="actions">
          <PlainButton small onClick={p.action.run}>
            {p.action.label}
          </PlainButton>
        </div>
      )}
    </div>
  );
}
