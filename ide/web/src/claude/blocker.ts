// What stops a session starting on the host: Claude Code not installed, too
// old, or not signed in. The doctor's Claude check says the same, with the same fixes.
import type { ClaudeStatus } from "../../../proto/ts/proto.ts";
import { signInCommand } from "../app/controller.ts";
import { setupURL } from "../sessions/model.ts";

/** Whether Claude Code is known to have no sign-in: any key it signs in with counts as one. */
export const signedOut = (s: ClaudeStatus): boolean => s.signedIn === false && !s.apiKey;

export interface ClaudeBlocker {
  kind: "install" | "update" | "signin";
  title: string;
  text: string;
}

/**
 * What blocks sessions on machine, or undefined when nothing is known to.
 * here: this window can run the sign-in; the phone cannot. provider names
 * the provider the sessions run on, "" for Anthropic; left out, it is the
 * project's, as the status says. Only Anthropic needs the sign-in.
 */
export function claudeBlocker(s: ClaudeStatus | undefined, machine: string, here = true, provider = s?.provider ?? ""): ClaudeBlocker | undefined {
  if (!s) return undefined;
  if (!s.installed)
    return {
      kind: "install",
      title: `Claude Code isn't installed on ${machine}`,
      text: `Sessions run Claude Code. Install it from ${setupURL}, then choose Check again. If it is still not found, restart Flockdeck so that it reads the new PATH.`,
    };
  // Every provider runs Claude Code, so it has to be new enough for all of them.
  if (s.needs)
    return {
      kind: "update",
      title: `Claude Code ${s.version} is too old on ${machine}`,
      text: here
        ? `Flockdeck needs ${s.needs} or later. Update it in a terminal here, then choose Check again.`
        : `Flockdeck needs ${s.needs} or later. Run claude update in a terminal on ${machine}, then choose Check again.`,
    };
  if (signedOut(s) && !provider)
    return {
      kind: "signin",
      title: `Claude Code isn't signed in on ${machine}`,
      text: here
        ? `Sessions need it signed in. Sign in here, or run ${signInCommand} in a terminal on ${machine}.`
        : `Sessions need it signed in. Sign in from Flockdeck on the computer, or run ${signInCommand} in a terminal on ${machine}.`,
    };
  return undefined;
}
