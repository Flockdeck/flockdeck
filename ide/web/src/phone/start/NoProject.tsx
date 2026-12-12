// What a phone tab that needs a project shows when none is open: what to do,
// and the way to Start, where a folder is opened.
import { useContext } from "preact/hooks";
import { useApp } from "../../app/ctx.ts";
import { Button } from "../../controls/index.ts";
import { PhoneNav } from "../app/navContext.ts";
import { noProjectText } from "./rules.ts";

export function NoProject() {
  const app = useApp();
  const nav = useContext(PhoneNav);
  return (
    <div class="placeholder">
      <p>{noProjectText(app.watchOnly)}</p>
      {!app.watchOnly && nav && (
        <Button variant="primary" onClick={() => nav.set({ tab: "start", screen: undefined })}>
          Open a project
        </Button>
      )}
    </div>
  );
}
