// The tree of a project's team: who started whom.
import type { Helper, Session, SessionState } from "../../../proto/ts/proto.ts";
import { plural } from "../app/text.ts";
import { stateLine } from "../sessions/model.ts";

export interface Node {
  id: string;
  name: string;
  roleId?: string | undefined;
  state: SessionState | "finished";
  depth: number;
  /** Answers its parent has not been given yet. */
  unread: number;
  /** It has an answer stored. */
  finished: boolean;
  /** Its session is still listed, so a tab can be opened on it. */
  open: boolean;
  /** The state in words, with the tool it is using; none once it has ended. */
  doing?: string | undefined;
  /** How many files its session has edited. */
  files: number;
  /** The folder it works in, whose branch is its work; "" for the project folder. */
  checkout: string;
  /** A helper in a worktree set: the worktree of each repository, in its checkout. */
  worktrees: string[];
}

/**
 * Sessions that started helpers or were started by one, parents before their
 * helpers. A helper whose session has ended stays, from what the host kept.
 */
export function tree(sessions: Session[], helpers: Helper[], projectId: string): Node[] {
  const mine = new Map(sessions.filter((s) => s.projectId === projectId).map((s) => [s.id, s]));
  const all = new Map<string, { parent: string; node: Omit<Node, "depth" | "unread"> }>();
  for (const s of mine.values()) {
    all.set(s.id, { parent: s.parentId ?? "", node: { id: s.id, name: s.name, roleId: s.roleId, state: s.state, finished: false, open: true, worktrees: [], ...seen(s) } });
  }
  for (const h of helpers) {
    const s = mine.get(h.sessionId);
    if (!s && !mine.has(h.parentId)) continue;
    const state = !s ? "exited" : h.state === "unknown" ? "unknown" : s.state;
    all.set(h.sessionId, {
      parent: h.parentId,
      node: { id: h.sessionId, name: s?.name ?? h.name, roleId: s?.roleId, state, finished: h.finished, open: !!s, worktrees: h.worktrees ?? [], ...(s ? { ...seen(s), ...(state === "unknown" && { doing: undefined }) } : { files: 0, checkout: "" }) },
    });
  }
  const children = new Map<string, string[]>();
  for (const [id, x] of all) {
    const parent = all.has(x.parent) ? x.parent : "";
    children.set(parent, [...(children.get(parent) ?? []), id]);
  }
  const unread = (id: string) => helpers.filter((h) => h.parentId === id && h.finished && !h.readByParent).length;
  const out: Node[] = [];
  const walk = (id: string, depth: number) => {
    out.push({ ...all.get(id)!.node, depth, unread: unread(id) });
    for (const c of children.get(id) ?? []) walk(c, depth + 1);
  };
  const team = new Set(helpers.flatMap((h) => [h.parentId, h.sessionId]));
  for (const id of children.get("") ?? []) if (team.has(id)) walk(id, 0);
  return out;
}

/** What a node shows of its session as it is now. */
const seen = (s: Session) => ({ doing: s.state === "exited" ? undefined : stateLine(s), files: s.filesTouched?.length ?? 0, checkout: s.checkout ?? "" });

/** A set's worktree named by its repository: its path in the set's folder. */
export const worktreeName = (checkout: string, worktree: string): string =>
  (worktree.startsWith(checkout) ? worktree.slice(checkout.length).replace(/^[\\/]/, "") : worktree).replaceAll("\\", "/");

export function nodeLine(n: Node, role: string | undefined): string {
  const state = n.finished && n.state === "exited" ? "finished" : (n.doing ?? n.state);
  const waiting = n.unread ? `${plural(n.unread, "result")} waiting to be read` : "";
  return [role, waiting || state, n.files ? `${plural(n.files, "file")} edited` : ""].filter(Boolean).join(", ");
}
