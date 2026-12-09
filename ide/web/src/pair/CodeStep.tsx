// The step where the person compares the safety code with the machine's.
import type { ComponentChildren } from "preact";
import { useState } from "preact/hooks";
import { Banner, Button } from "../controls/index.ts";
import { Checkbox } from "../controls/Toggle.tsx";

export function CodeStep(p: {
  machine: string;
  /** The safety code as shown, and what follows the buttons. Passed in so this file has no styles of its own. */
  code: ComponentChildren;
  footer?: ComponentChildren;
  sameName: boolean;
  onMatches: () => void;
  onDoesNotMatch: () => void;
}) {
  // A machine with a name you already use has to be acknowledged first.
  const [seen, setSeen] = useState(false);
  const locked = p.sameName && !seen;
  // Neither button is the default and nothing takes the focus, so Enter
  // chooses nothing.
  return (
    <>
      {p.sameName && (
        <Banner
          tone="warning"
          title={`You already have a machine called ${p.machine} with a different identity. This is a different machine, or someone pretending to be yours.`}
        />
      )}
      {p.sameName && (
        <Checkbox label="I understand this is not the machine I paired before" checked={seen} onChange={setSeen} />
      )}
      <p>Check this matches {p.machine}.</p>
      {p.code}
      <div class="remote-actions">
        <Button
          variant="primary"
          disabledReason={locked ? "Tick the box above first. This machine has the same name as one you already have." : undefined}
          onClick={p.onMatches}
        >
          It matches
        </Button>
        <Button variant="danger" onClick={p.onDoesNotMatch}>
          It does not match
        </Button>
      </div>
      {p.footer}
    </>
  );
}
