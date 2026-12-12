// The headless first run is five steps. The first four (install, turn on
// Remote, pair a device, verify it) are done in a shell on the machine; the
// fifth, signing in to Claude, in the first window that reaches it through the
// relay.
import { find, tabId, type Layout } from "../app/layout.ts";

/** The status bar's setup line, while a remote window has the sign-in tab open. */
export function setupStep(remote: boolean, layout: Layout): string | undefined {
  return remote && find(layout, tabId({ kind: "signin" })) ? "Last setup step: sign in to Claude" : undefined;
}
