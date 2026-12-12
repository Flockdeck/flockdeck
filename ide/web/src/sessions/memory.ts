// Starting a session on a computer short of memory: the host answers with
// what is free and what a session takes, and the user chooses.
import type { Controller } from "../app/controller.ts";
import { HostError } from "../net/transport.ts";

/**
 * Runs go. When the host answers that the computer is short of memory, it
 * says so with Start anyway and Cancel, and runs go again with startAnyway
 * if the user chooses to. True when it asked.
 */
export async function startOrAsk(app: Controller, go: (startAnyway?: true) => Promise<void>): Promise<boolean> {
  try {
    await go();
    return false;
  } catch (e) {
    if (!(e instanceof HostError) || e.code !== "low_memory") throw e;
    app.store.set({
      dialog: { kind: "confirm", title: "Memory is low", text: e.message, action: "Start anyway", busy: "Starting...", run: () => go(true) },
    });
    return true;
  }
}
