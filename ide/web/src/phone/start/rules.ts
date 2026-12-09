import { readOnlyReason } from "../../app/text.ts";
export interface StartState {
  readOnly: boolean;
  projectId: string | undefined;
  uploading: boolean;
  /** Why the branch name will not do, when a worktree is asked for. */
  branchError: string | undefined;
}

/** Why Start cannot be pressed, or undefined. */
export function startBlocked(s: StartState): string | undefined {
  if (s.readOnly) return readOnlyReason;
  if (!s.projectId) return "Open a project on the machine first";
  if (s.uploading) return "Waiting for the photo to upload";
  return s.branchError;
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
