// Under a terminal whose process has ended: its next step, as a button. What
// it says was announced as the process ended, so this is not read out again.
import { Button } from "../controls/index.ts";
import { useApp } from "../app/ctx.ts";
import type { NextStep } from "../app/controller.ts";

/** What is said once a terminal's process ends: that it has, and what can be done. */
export const endedText = (name: string, next: NextStep | undefined): string =>
  `${name || "The terminal"} has ended.${next ? ` ${next.said}` : ""}`;

export function Ended(p: { id: string }) {
  const next = useApp().nextStep(p.id);
  if (!next) return null;
  return (
    <p class="term-ended muted">
      The process has ended.{" "}
      <Button variant="link" small onClick={next.run}>
        {next.label}
      </Button>
    </p>
  );
}
