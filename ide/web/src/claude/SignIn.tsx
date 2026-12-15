// The CLI's sign-in in a terminal, and the steps beside it. It needs
// no project and no browser on the machine.
import { useState } from "preact/hooks";
import { useApp, useAppPick } from "../app/ctx.ts";
import { Button, Status } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { signInCommand } from "../app/controller.ts";
import { claudeBlocker } from "./blocker.ts";
import { TerminalView } from "../term/TerminalView.tsx";
import { OwnerButton } from "../app/owner.tsx";

export function SignInTerminal() {
  const app = useApp();
  const { signinTerm } = useAppPick("signinTerm", "conn");
  if (signinTerm) return <TerminalView key={signinTerm} id={signinTerm} kind="shell" name="Sign-in" />;
  return (
    <div class="centre">
      <OwnerButton variant="primary" onClick={() => void app.signIn()}>
        Start sign-in
      </OwnerButton>
    </div>
  );
}

export function SignInHelp() {
  const app = useApp();
  useAppPick("conn");
  const checking = useAction();
  const [left, setLeft] = useState<string>();
  // Done asks the host again: the tabs close only once Claude Code says it is signed in.
  const done = () =>
    void checking.run(async () => {
      const s = await app.checkClaude(true);
      // Only the sign-in is this tab's to finish; anything else shows where it opens.
      const b = claudeBlocker(s, app.machine);
      if (b?.kind === "signin") return setLeft(`${b.title}. Finish the steps in the terminal, then press Done again.`);
      app.close("signin");
      app.close("signinHelp");
      app.open({ kind: "projects" });
    });
  return (
    <div class="signin-help">
      <h2>Sign in to Claude</h2>
      <p>
        The terminal beside this runs <code>{signInCommand}</code> on {app.machine}. Sessions need Claude Code signed in.
      </p>
      <ol>
        <li>Open the address it prints, on this device.</li>
        <li>Sign in with your own Claude plan.</li>
        <li>Paste the code the page shows into the terminal and press Enter.</li>
      </ol>
      <p class="muted">
        Other routes: claude setup-token, or an API key. If ANTHROPIC_API_KEY is set on {app.machine} it overrides a subscription sign-in.
      </p>
      <p class="muted">Claude also asks you to trust each new folder, in the same terminal. Flockdeck never asks for your Claude password.</p>
      <Button variant="primary" busyLabel={checking.busy ? "Checking..." : undefined} onClick={done}>
        Done
      </Button>
      <Status text={left} />
    </div>
  );
}
