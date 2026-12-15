// What stops a session starting, and the way past it: install Claude Code,
// sign in, update it in a terminal opened here, or check again.
// ClaudeBlockerBanner shows it.
import { useApp } from "../app/ctx.ts";
import { Banner, Button } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { setupURL } from "../sessions/model.ts";
import type { ClaudeBlocker } from "./blocker.ts";
import { runInTerminal, updateCommand } from "./terminal.ts";

/** here: this window can run the sign-in, which the phone layout cannot. */
export function BlockerBanner({ blocker: b, here }: { blocker: ClaudeBlocker; here: boolean }) {
  const app = useApp();
  const checking = useAction();
  return (
    <Banner tone="warning" title={b.title}>
      <span>{b.text}</span>
      <div class="actions">
        {b.kind === "install" ? (
          <a class="btn btn-primary btn-small" href={setupURL} target="_blank" rel="noreferrer">
            Install Claude Code
          </a>
        ) : b.kind === "signin" ? (
          here && (
            <Button small variant="primary" disabledReason={app.whyReadOnly} onClick={() => void app.signIn()}>
              Sign in
            </Button>
          )
        ) : (
          here && (
            <Button small variant="primary" disabledReason={app.whyReadOnly} onClick={() => void runInTerminal(app, updateCommand)}>
              Update Claude Code
            </Button>
          )
        )}
        <Button small busyLabel={checking.busy ? "Checking..." : undefined} onClick={() => void checking.run(() => app.checkClaude(true))}>
          Check again
        </Button>
      </div>
    </Banner>
  );
}
