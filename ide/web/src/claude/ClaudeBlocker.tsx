// The banner that says what stops a session starting, where the next step is
// to start one: the first screen, New session and the phone's Start.
import { useEffect } from "preact/hooks";
import { useApp, useAppPick } from "../app/ctx.ts";
import { Banner, Button } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { setupURL } from "../sessions/model.ts";
import { claudeBlocker } from "./blocker.ts";

/**
 * here: this window can run the sign-in, which the phone layout cannot.
 * provider: the provider the session to start runs on, "" for Anthropic;
 * left out, the project's.
 */
export function ClaudeBlockerBanner(p: { here?: boolean; provider?: string }) {
  const here = p.here ?? true;
  const app = useApp();
  // A key saved for a project counts for that project, so a switch asks again.
  const { conn, claude, projectId } = useAppPick("conn", "claude", "projectId");
  useEffect(() => void app.checkClaude(), [conn.status, projectId]);
  const checking = useAction();
  const b = claudeBlocker(claude, app.machine, here, p.provider ?? claude?.provider ?? "");
  if (!b || app.watchOnly) return null;
  const again = (
    <Button small busyLabel={checking.busy ? "Checking..." : undefined} onClick={() => void checking.run(() => app.checkClaude(true))}>
      Check again
    </Button>
  );
  return (
    <Banner tone="warning" title={b.title}>
      <span>{b.text}</span>
      <div class="actions">
        {b.kind === "install" ? (
          <a class="btn btn-primary btn-small" href={setupURL} target="_blank" rel="noreferrer">
            Install Claude Code
          </a>
        ) : (
          here && (
          <Button small variant="primary" disabledReason={app.whyReadOnly} onClick={() => void app.signIn()}>
            Sign in
          </Button>
          )
        )}
        {again}
      </div>
    </Banner>
  );
}
