// The banner that says what stops a session starting, where the next step is
// to start one: the first screen, New session and the phone's Start. The
// status is checked here; the banner itself loads only when something
// stops sessions.
import { useEffect } from "preact/hooks";
import { useApp, useAppPick } from "../app/ctx.ts";
import { lazy } from "../app/lazy.tsx";
import { claudeBlocker } from "./blocker.ts";

const BlockerBanner = lazy(() => import("./BlockerBanner.tsx").then((m) => m.BlockerBanner), "");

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
  const b = claudeBlocker(claude, app.machine, here, p.provider ?? claude?.provider ?? "");
  if (!b || app.watchOnly) return null;
  return <BlockerBanner blocker={b} here={here} />;
}
