// Where the phone companion is: one of five tabs, and at most one screen over
// it. A plain value, so it can be tested without a browser.
import { createStore, type Store } from "../../app/store.ts";

export const tabs = ["sessions", "start", "review", "files", "more"] as const;
type PhoneTab = (typeof tabs)[number];

export const tabNames: Record<PhoneTab, string> = { sessions: "Sessions", start: "Start", review: "Review", files: "Files", more: "More" };

export type Screen =
  | { kind: "session"; sessionId: string; cards?: boolean }
  /** For a session in a worktree set: worktree is the one shown, of its worktrees. */
  | { kind: "branch"; sessionId: string; worktree?: string; worktrees?: string[] }
  | { kind: "team" }
  | { kind: "whatsNew" }
  /** An earlier conversation, read over Start; title heads it until it loads. */
  | { kind: "conversation"; projectId: string; conversationId: string; title: string; find?: string }
  | { kind: "file"; path: string; line?: number | undefined; checkout?: string };

export interface Nav {
  tab: PhoneTab;
  screen: Screen | undefined;
  /** A changed file whose diff Review opens with. */
  reviewFile?: string | undefined;
  /** Start's New or Earlier, kept while a conversation read from Earlier is open over it. */
  startMode?: "new" | "resume" | undefined;
  /** A role for Start to choose once, as Start a team in Team asks. */
  startRole?: string | undefined;
  /** The conversation last read from Earlier, whose row takes the focus back. */
  lastRead?: string | undefined;
  /** A field for More to give the focus once, as a limit's Add a provider sends the reader to it. */
  moreSeek?: "addProvider" | undefined;
}

export const createNav = (): Store<Nav> => createStore<Nav>({ tab: "sessions", screen: undefined });
