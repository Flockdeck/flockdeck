// What the host this window is connected to has. A phone or a browser can be
// on a newer Flockdeck than the desktop it reaches, and an older host has
// none of what came after it: hello's minor version says how far it goes
// (ide/proto/frame.go).
import type { ConnectionState } from "../net/transport.ts";

/** What came after the first host, with the minor version that added it. */
const since = {
  renameShell: 1,
  externalFiles: 1,
  typedAnswers: 1,
  memoryAsk: 1,
  providers: 2,
  limits: 3,
  answers: 6,
  findFiles: 7,
  pushFocus: 8,
  stagedCommit: 11,
  gitInit: 12,
  cancelPull: 15,
  compareCommits: 16,
  shelveLeft: 17,
  restoreDropped: 19,
  queueWas: 20,
  defaultRelay: 21,
  clearLimit: 23,
  moveAfterTurn: 24,
} as const;

export type HostFeature = keyof typeof since;

interface Connected {
  state: { conn: ConnectionState };
  machine: string;
}

/**
 * Whether the host has feature. Before a host has answered, it is taken to:
 * what it has is not known yet, and the newest is the likeliest.
 */
export function hostHas(app: Connected, feature: HostFeature): boolean {
  const { conn } = app.state;
  return conn.status !== "connected" || conn.hello.minor >= since[feature];
}

/** What each that is shown disabled lets a person do, as its reason says it. */
const doing = {
  externalFiles: "read files outside the project",
  typedAnswers: "answer in your own words",
  providers: "run sessions on another provider",
  answers: "answer several questions from here",
  gitInit: "make this folder a git repository",
} satisfies Partial<Record<HostFeature, string>>;

/** Why the host cannot do what feature needs, or undefined when it can. */
export function whyHostCannot(app: Connected, feature: keyof typeof doing): string | undefined {
  return hostHas(app, feature) ? undefined : `Update Flockdeck on ${app.machine} to ${doing[feature]}.`;
}
