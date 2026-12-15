// The commit message being written, kept on this device for each repository
// of each checkout. Going to another worktree and back, or a phone reloading
// a page it put in the background, finds it as it was left.
import type { Storage } from "../app/storage.ts";
import type { Store } from "../app/store.ts";

/** What the draft is kept by: the project, the checkout's folder and its repository. */
export interface DraftPlace {
  projectId: string | undefined;
  checkout: string;
  repo: string;
}

const key = (p: DraftPlace) => `flockdeck.commitDraft.${p.projectId ?? ""}.${p.checkout}.${p.repo}`;

/** The draft kept for p, or empty. */
export const commitDraft = (storage: Storage, p: DraftPlace): string => (p.projectId ? (storage.getItem(key(p)) ?? "") : "");

/**
 * Keeps the message as it is typed. An amend's message, which is the last
 * commit's, is not kept: amending is not, and without it the message would
 * make a new commit.
 */
export function keepCommitDraft<S extends { commitMessage: string; amending: unknown }>(store: Pick<Store<S>, "get" | "subscribe">, storage: Storage, place: (s: S) => DraftPlace): () => void {
  let seen = "";
  return store.subscribe(() => {
    const s = store.get();
    const at = place(s);
    if (!at.projectId || s.amending) return;
    const k = key(at);
    const now = `${k}\n${s.commitMessage}`;
    if (now === seen) return;
    seen = now;
    if (s.commitMessage.trim()) storage.setItem(k, s.commitMessage);
    else storage.removeItem(k);
  });
}
