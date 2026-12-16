// The git repositories of a project. A project folder is one repository, or
// holds several, as a folder of related clones does. In the second case each
// repository is reached by its own folder: git works on the repository the
// current file is in, or the one picked in Changes.
import type { Repo } from "../../../proto/ts/proto.ts";
import { visible } from "../app/text.ts";
import { isScratch } from "../scratch/model.ts";
import { within } from "../files/paths.ts";

/** A folder spelled one way: forward slashes, no slash at the end, in one case, as Windows compares them. */
export const folderKey = (path: string) => path.replaceAll("\\", "/").replace(/\/+$/, "").toLowerCase();

/** Whether two checkouts are the same folder, "" being the project folder at root. */
export const sameCheckout = (a: string, b: string, root: string) => folderKey(a || root) === folderKey(b || root);

/** Whether the project folder holds repositories rather than being one. */
export const severalRepos = (repos: readonly Repo[] | undefined): repos is readonly Repo[] => !!repos && repos.length > 0 && repos[0]!.path !== "";

/** The folder of repository repo of the project folder root, spelled as root is. */
export function repoFolder(root: string, repo: string): string {
  if (!repo) return root;
  const sep = root.includes("\\") ? "\\" : "/";
  return root.replace(/[\\/]+$/, "") + sep + repo.replaceAll("/", sep);
}

/** The repository that holds path, a path in the project folder: the one whose folder is the longest start of it. */
export function repoOfPath(repos: readonly Repo[], path: string): Repo | undefined {
  let best: Repo | undefined;
  for (const r of repos) {
    if (r.path && within(path, r.path) && r.path.length > (best?.path.length ?? -1)) best = r;
  }
  return best;
}

/** The repository whose own folder checkout is, in the project folder root. */
export function repoAtFolder(repos: readonly Repo[], root: string, checkout: string): Repo | undefined {
  if (!checkout) return undefined;
  const key = folderKey(checkout);
  return repos.find((r) => r.path && folderKey(repoFolder(root, r.path)) === key);
}

/** Where git finds a file of the project: its repository's folder and the path in it. */
export interface GitFile {
  checkout: string;
  path: string;
}

/**
 * Where git finds path of checkout: as it is, unless checkout is the project
 * folder and that holds repositories, when it is the repository's folder and
 * the rest of the path. A file in no repository has none.
 */
export function gitFile(repos: readonly Repo[] | undefined, root: string, checkout: string, path: string): GitFile | undefined {
  if (isScratch(checkout)) return undefined;
  if (checkout || !severalRepos(repos)) return { checkout, path };
  const r = repoOfPath(repos, path);
  return r && { checkout: repoFolder(root, r.path), path: path === r.path ? "" : path.slice(r.path.length + 1) };
}

/**
 * The file in the project folder that path of a repository's own folder is,
 * as Files and the editor name it; other checkouts are left as they are.
 */
export function projectFile(repos: readonly Repo[] | undefined, root: string, checkout: string, path: string): GitFile {
  const r = severalRepos(repos) ? repoAtFolder(repos, root, checkout) : undefined;
  return r ? { checkout: "", path: path ? r.path + "/" + path : r.path } : { checkout, path };
}

/**
 * The repository git works on in a project folder that holds several: the
 * one picked, while it is still there, else the first.
 */
export function chosenRepo(repos: readonly Repo[], picked: string): Repo | undefined {
  return repos.find((r) => r.path === picked) ?? repos[0];
}

/** A repository as a list names it: its folder, and its branch when it has one. */
export const repoLabel = (r: Repo) => (r.branch ? `${visible(r.path)} · ${visible(r.branch)}` : visible(r.path));
