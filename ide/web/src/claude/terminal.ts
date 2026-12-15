// A Claude Code command typed into a new shell in the dock, for what Claude
// Code does only from a terminal: signing in from the command line, updating.
import type { Controller } from "../app/controller.ts";

/** The command that updates Claude Code. */
export const updateCommand = "claude update";

/** Opens a shell in the dock and types command into it. */
export async function runInTerminal(app: Controller, command: string): Promise<void> {
  app.showPane("terminal");
  const id = await app.openShell();
  if (id) await app.attempt(() => app.transport.call("term.input", { id, data: command + "\r" }));
}
