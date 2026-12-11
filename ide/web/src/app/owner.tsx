// Controls only an Owner can use. A Watch device does not see them: hiding an
// action loses nothing. While away, they are disabled and say so.
import { Button, type ButtonProps } from "../controls/index.ts";
import { useApp, useAppPick } from "./ctx.ts";

/** A Button for an Owner's action: hidden on a Watch device, and disabled while not connected. */
export function OwnerButton(p: ButtonProps) {
  const app = useApp();
  useAppPick("conn");
  if (app.watchOnly) return null;
  return <Button {...p} disabledReason={app.whyReadOnly ?? p.disabledReason} />;
}
