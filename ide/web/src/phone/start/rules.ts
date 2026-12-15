interface StartState {
  readOnly: boolean;
  projectId: string | undefined;
  uploading: boolean;
  /** Why the branch name will not do, when a worktree is asked for. */
  branchError: string | undefined;
  /** Why the host would refuse the start as it is set, such as a Claude Code too old for the effort. */
  refused?: string | undefined;
}

/** Why Start cannot be pressed, or undefined. */
export function startBlocked(s: StartState): string | undefined {
  if (s.readOnly) return "Not connected";
  if (!s.projectId) return "Open a project first";
  if (s.uploading) return "Waiting for the photo to upload";
  return s.branchError ?? s.refused;
}

/** What Review and Files say with no project open: an Owner opens one in Start. */
export const noProjectText = (watchOnly: boolean): string => (watchOnly ? "No project is open." : "No project is open. Open a folder of code to see its files and changes here.");

export { optionsLine } from "../../sessions/model.ts";
