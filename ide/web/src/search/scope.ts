// Where a search of the files looks, said above its results: which project
// or worktree, and what is left out.
import type { Repo, Session } from "../../../proto/ts/proto.ts";
import { visible } from "../app/text.ts";
import { severalRepos } from "../repos/repos.ts";
import { isScratch } from "../scratch/model.ts";
import { checkoutName } from "../sessions/model.ts";

/** What every search of the files leaves out. */
export const leftOut = "Files git ignores, binary files and links are not searched.";

/**
 * Where a search in checkout looks. A worktree names the session working in
 * it, so a match there is not taken for the project folder's, and a project
 * of several repositories says it covers them all.
 */
export function scopeText(
  project: { name: string } | undefined,
  checkout: string,
  sessions: readonly Pick<Session, "name" | "checkout">[] | undefined,
  repos: readonly Repo[] | undefined,
): string {
  if (isScratch(checkout)) return "In your scratch files.";
  if (checkout) {
    const by = sessions?.find((s) => s.checkout === checkout);
    const where = checkoutName({ checkout });
    return `In the worktree ${where}${by ? `, where ${visible(by.name)} works` : ""}, not the project folder. ${leftOut}`;
  }
  const name = project ? visible(project.name) : "the project";
  return severalRepos(repos) ? `In ${name}, all ${repos.length} repositories. ${leftOut}` : `In ${name}. ${leftOut}`;
}
