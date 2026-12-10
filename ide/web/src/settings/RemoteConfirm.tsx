import type { ComponentChildren } from "preact";
import { Button } from "../controls/Button.tsx";
import { Dialog } from "../controls/Surfaces.tsx";

/** A confirmation for a change that cuts devices off. Cancel has the focus, so a stray Enter does nothing. */
export function RemoteConfirm(p: {
  title: string;
  action: string;
  variant: "primary" | "primary-danger";
  onConfirm: () => void;
  onCancel: () => void;
  children: ComponentChildren;
}) {
  return (
    <Dialog
      title={p.title}
      onCancel={p.onCancel}
      actions={
        <>
          <Button variant={p.variant} onClick={p.onConfirm}>
            {p.action}
          </Button>
          <Button initialFocus onClick={p.onCancel}>
            Cancel
          </Button>
        </>
      }
    >
      {p.children}
    </Dialog>
  );
}
