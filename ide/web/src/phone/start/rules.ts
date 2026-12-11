interface StartState {
  readOnly: boolean;
  projectId: string | undefined;
  uploading: boolean;
  /** Why the branch name will not do, when a worktree is asked for. */
  branchError: string | undefined;
}

/** Why Start cannot be pressed, or undefined. */
export function startBlocked(s: StartState): string | undefined {
  if (s.readOnly) return "Not connected";
  if (!s.projectId) return "Open a project first";
  if (s.uploading) return "Waiting for the photo to upload";
  return s.branchError;
}

/** What Review and Files say with no project open: an Owner opens one in Start. */
export const noProjectText = (watchOnly: boolean): string => (watchOnly ? "No project is open." : "No project is open. Open one in Start.");

/** What the closed Options line says: the choices that are not the
 * defaults, or "defaults". */
export function optionsLine(o: { model: string; role?: string; mode: string; effort: string }): string {
  const set = [o.model, o.role, o.mode, o.effort && `${o.effort} effort`].filter(Boolean);
  return set.length ? set.join(", ") : "defaults";
}

/** A branch name from the first message, to be edited or kept. */
export const suggestBranch = (message: string): string =>
  message
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .split("-")
    .slice(0, 5)
    .join("-")
    .slice(0, 40);
