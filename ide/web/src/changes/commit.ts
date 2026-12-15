// The commit being written, as it is when nothing has been: kept apart from
// the git actions, which load only when one is wanted.

/** The state of a commit not yet started. */
export const noCommit = () => ({ commitMessage: "", unchecked: new Set<string>(), amending: undefined, statusError: undefined, gitError: undefined, pushRejected: undefined });
