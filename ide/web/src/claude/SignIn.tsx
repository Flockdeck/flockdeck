// h-signin: the CLI's sign-in in a terminal, and the steps beside it. It needs
// no project and no browser on the machine.
import { useApp, useAppState } from "../app/ctx.ts";
import { Button } from "../controls/index.ts";
import { TerminalView } from "../term/TerminalView.tsx";

export function SignInTerminal() {
  const app = useApp();
  const { signinTerm } = useAppState();
  if (signinTerm) return <TerminalView key={signinTerm} id={signinTerm} kind="shell" />;
  return (
    <div class="centre">
      <Button variant="primary" disabledReason={app.readOnly ? "Not available while read only" : undefined} onClick={() => void app.signIn()}>
        Start sign-in
      </Button>
    </div>
  );
}

export function SignInHelp() {
  const app = useApp();
  const done = () => {
    app.close("signin");
    app.close("signinHelp");
    app.open({ kind: "projects" });
  };
  return (
    <div class="signin-help">
      <h2>Sign in to Claude</h2>
      <ol>
        <li>Open the address in the terminal on this device.</li>
        <li>Sign in with your own plan.</li>
        <li>Paste the code back.</li>
      </ol>
      <p class="muted">
        Other routes: claude setup-token, or an API key. If ANTHROPIC_API_KEY is set on {app.machine} it overrides a subscription sign-in.
      </p>
      <p class="muted">Claude also asks you to trust each new folder, in the same terminal. Flockdeck never asks for your Claude password.</p>
      <Button variant="primary" onClick={done}>Done, open a project</Button>
    </div>
  );
}
