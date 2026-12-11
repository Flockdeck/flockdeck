// How a project pulls a branch that has moved on as well as fallen behind:
// asked the first time, then kept on the host for the project, so every
// device pulls the same way. A pull that names no way uses the kept one.
import type { Project, PullMode } from "../../../proto/ts/proto.ts";
import type { Transport } from "../net/transport.ts";

export interface PullModeWindow {
  readonly transport: Pick<Transport, "call">;
  replaceProject(project: Project): void;
}

/** Keeps mode for the project, or with none forgets it, so the next such pull asks. */
export async function setPullMode(w: PullModeWindow, projectId: string, mode: PullMode | undefined): Promise<void> {
  w.replaceProject(await w.transport.call("projects.setPullMode", { projectId, ...(mode ? { mode } : {}) }));
}
