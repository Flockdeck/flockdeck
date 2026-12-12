// Where the phone companion is: one of five tabs, and at most one screen over
// it. A plain value, so it can be tested without a browser.
import { createStore, type Store } from "../../app/store.ts";

export const tabs = ["sessions", "start", "review", "files", "more"] as const;
type PhoneTab = (typeof tabs)[number];

export const tabNames: Record<PhoneTab, string> = { sessions: "Sessions", start: "Start", review: "Review", files: "Files", more: "More" };

export type Screen =
  | { kind: "session"; sessionId: string; cards?: boolean }
  /** worktree is one of a worktree set's, for a session in a set. */
  | { kind: "branch"; sessionId: string; worktree?: string }
  | { kind: "team" }
  | { kind: "file"; path: string; line?: number | undefined; checkout?: string };

export interface Nav {
  tab: PhoneTab;
  screen: Screen | undefined;
}

export const createNav = (): Store<Nav> => createStore<Nav>({ tab: "sessions", screen: undefined });
