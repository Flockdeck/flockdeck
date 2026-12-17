// A host held in memory that speaks the real framing. Used by the tests and the
// dev server's ?fake.
import { defaults } from "../settings/defaults.ts";
import {
  FrameClose, FrameControl, FrameData, FrameReset, FrameWindow, DigestFrom, Major, MaxData, Minor, ScratchCheckout, StreamWindow, TermReplaySize, methodRoles,
  type AuditEntry, type CompareBranchesResult, type OperationProgress, type ResetPreview, type ReviewComment, type Change, type HistoryAuthor, type HistoryEntry, type HistoryFile, type Desktop, type Device, type DeviceNotice, type Entry, type Events, type PendingRequest, type Key, type Project, type ChecksState, type AgentRole, type MergeState, type BranchSummary, type RunConfig, type RemoteState, type Role, type Settings, type TeamState, type Result, type Session, type Terminal, type Usage, type Worktree, type Overlap, type MergeOrder, type IgnoredFiles, type LSPServer, type PushStatus, type CommitInfo, type CommitFile, type BlameResult, type FolderEntry, type LineLogResult, type LSPDocumentSymbol, type LSPSymbol, type LSPRange, type PushPlan, type Repo, type LiveTemplate, type Tag, type LSPAction, type BisectState, type ReviewFile, type ReplacedFile, type Patch, type Shelf, type DoctorCheck, type Turn, type Provider, type ProviderPreset, type ProviderStatus, type Limits, type StateNotice
} from "../../../proto/ts/proto.ts";
import type { Code, Reason } from "../../../proto/ts/proto.ts";
import type { Connect, SocketHandlers } from "./client.ts";
import { decodeFrame, encodeFrame, utf8, windowFrame } from "./frames.ts";
import { HostError } from "./transport.ts";
import { canonicalDigest, makePatch } from "./patch.ts";
import { FakeDebug } from "./fakedebug.ts";
import { FakeTests } from "./faketests.ts";
import { branchFiles } from "../review/model.ts";
import { sameServer } from "../providers/setup.ts";

/** The files of a diff, with their counts, none cut. */
const listed = (diff: string): ReviewFile[] =>
  branchFiles(diff).map((f) => ({
    path: f.path,
    rel: f.path,
    added: f.lines.filter((l) => l?.sign === "+").length,
    removed: f.lines.filter((l) => l?.sign === "-").length,
  }));

interface FakeFile {
  text: string;
  version: number;
}

interface Up {
  size: number;
  parts: Uint8Array[];
  finish: (bytes: Uint8Array) => void;
}

interface Link {
  handlers: SocketHandlers;
  open: boolean;
  greeted: boolean;
  /** The events the client named with events.want; undefined, every one. */
  wants?: Set<string>;
  /** The events not sent to it, for an events.want that names them, as the host holds them. */
  unsent: { event: string; data: unknown }[];
  credit: Map<number, number>;
  queued: Map<number, Uint8Array[]>;
  ending: Set<number>;
  /** The last large answer sent for each method and params. */
  sent: Map<string, { digest: string; result: unknown }>;
  /** Gone without a close, as a socket is after the phone slept: nothing arrives either way. */
  dead?: boolean;
}

const text = (b: Uint8Array) => new TextDecoder().decode(b);

/**
 * A response as the host writes it (ide/proto/control.go): a large result
 * that opens no stream has a digest, and is left out when the window has it,
 * or sent as a patch to the one sent for the same key on this link.
 */
function answer(link: Link, id: number, key: string, result: unknown, have: string | undefined, spoil?: (p: Patch) => void) {
  const json = JSON.stringify(result ?? {});
  if (json.length < DigestFrom || typeof (result as { stream?: unknown })?.stream === "number") return { id, result };
  const digest = fakeDigest(json);
  const was = link.sent.get(key);
  link.sent.set(key, { digest, result: JSON.parse(json) });
  if (digest === have) return { id, digest, same: true };
  const patch = have && was?.digest === have ? makePatch(was.result, JSON.parse(json)) : undefined;
  if (!patch) return { id, result, digest };
  return canonicalDigest(JSON.parse(json)).then((check) => {
    const sent = { ...patch, check };
    spoil?.(sent);
    return { id, digest, patch: sent };
  });
}

// Not SHA-256: the fake only needs equal answers to get equal digests.
function fakeDigest(json: string): string {
  let h = 0x811c9dc5;
  for (let i = 0; i < json.length; i++) h = Math.imul(h ^ json.charCodeAt(i), 0x01000193);
  return `${(h >>> 0).toString(36)}.${json.length}`;
}

export class FakeHost {
  settings: Settings = defaults;
  remote: RemoteState = {
    enabled: true, connected: true, relay: "https://remote.flockdeck.ai", clientOrigin: "https://app.flockdeck.ai", local: true,
    account: { email: "j***@example.com", plan: "Pro", subscribed: true, desktops: 2 },
  };
  desktops: Desktop[] = [
    { id: "me", name: "build-01", online: true, self: true },
    { id: "lab", name: "lab-02", online: false, self: false, lastSeen: "2026-12-01T09:00:00Z" },
  ];
  log: string[] = [];
  /** Whether calls come from the host's own computer, where alone starting at sign-in and pairing by email are turned on. */
  local = true;
  /** Whether the host starts at sign-in. */
  autostart = true;
  /** Whether the host takes devices paired by email. */
  emailPairing = true;
  /** The device notices the host keeps, as devices.list gives them. */
  deviceNotices: DeviceNotice[] = [];
  /** What host.doctor finds. */
  /** The release the host runs, as hello gives it, and its notes. */
  version = "fake";
  releaseNotes = "";
  /** The state files moved aside that no Owner window has dismissed. */
  stateNotices: StateNotice[] = [];
  doctor: DoctorCheck[] = [
    { name: "Claude Code", status: "ok", detail: "2.1.300" },
    { name: "Disk space", status: "warn", detail: "3.0 GB free", fix: "Free some space on the drive that holds /home/me/.config/flockdeck-ide." },
  ];
  role: Role = "owner";
  machine = "build-01";
  /** The protocol's minor version, as hello gives it. Below Minor, what came after is refused, as an older host refuses it. */
  minor = Minor;
  /** A refusal as a host of this minor sends it: with its reason from minor 18, by its words alone before. */
  #refusal(code: Code, message: string, reason: Reason): HostError {
    return new HostError(code, message, undefined, this.minor >= 18 ? reason : undefined);
  }
  /** What only a window on the machine may do, in the words of this minor's host. */
  #atMachine(): HostError {
    return this.minor >= 18 ? this.#refusal("forbidden", "this can only be done on the machine itself", "at_machine") : new HostError("forbidden", "this can only be done on this computer");
  }
  /** Refuse every connection, as a stopped host does. */
  down = false;
  refuseToken = false;
  /** The folders files.browse lists, by path, and the home folder it starts in. */
  home = "/home/me";
  folders: Record<string, string[]> = { "/": ["home"], "/home": ["me"], "/home/me": ["code", "notes"], "/home/me/code": ["app"], "/home/me/code/app": [], "/home/me/notes": [] };
  /** What claude.status says of the sign-in, and how often it was asked. */
  signedIn: boolean | undefined = true;
  /** The Claude Code version Flockdeck needs, when the installed one is older. */
  claudeNeeds: string | undefined;
  claudeAsked = 0;
  /** A key in the host's environment, or apiKeyHelper, which claude.status counts for every project. */
  apiKey = false;
  /** Whether claude.status finds Claude Code on the host. */
  claudeInstalled = true;
  /** The most entries files.tree lists of a folder before it says the rest are left out. */
  treeLimit = Infinity;
  /** Projects whose folder was deleted from the disk under them. */
  gone = new Set<string>();
  projects: Project[] = [];
  #closed: Project[] = [];
  /** Files by project id and then path. A path ending in / is an empty folder. */
  files = new Map<string, Map<string, FakeFile>>();
  sessions: Session[] = [];
  /** What vcs.worktrees.ignored answers. */
  ignored: IgnoredFiles = { count: 0, bytes: 0, paths: [] };
  worktrees: Worktree[] = [{ path: "/work/orchard", branch: "main", main: true, kept: "the project folder" }];
  /** What vcs.worktrees.list says two trees share, and git predicts will conflict. */
  overlaps: Overlap[] = [];
  /** What vcs.worktrees.list gives as the merge order. */
  order: MergeOrder[] = [];
  usage: Usage = { statusLine: false, windows: [], sessions: [] };
  requests: PendingRequest[] = [];
  keys: Key[] = [];
  /** The user's providers, after the built-in one; tokens kept apart, as the host keeps them out of every reply. */
  providers: Provider[] = [];
  providerTokens = new Map<string, string>();
  /** Providers whose server does not answer: a test or start on one is refused. */
  unreachable = new Set<string>();
  providerModels: string[] = ["qwen3-coder", "glm-4.7-flash"];
  /** Whether the Anthropic sign-in has run out, as limits.get says. */
  limits: Limits = { limited: false };
  /** Where the server of each Ollama provider is; one not here is stopped. */
  providerStates = new Map<string, ProviderStatus>();
  checks: ChecksState = { present: false, allowed: false, commit: "3f9c1a2", dirty: false, checks: [], runs: [] };
  /** What checks.output gives for any check. */
  checkOutput = "ok\n";
  /** As the machine starts with them, before the user changes any (internal/spawn/roles.go). */
  roles: AgentRole[] = [
    { id: "manager", name: "manager", maySpawn: true, briefing: "Plan the work and delegate it to helpers with the flockdeck spawn tool. Wait for their answers and check them." },
    { id: "worker", name: "worker", maySpawn: false, briefing: "Do the one task you were given, in your own working tree. Your final answer goes back to the session that started you." },
    { id: "reviewer", name: "reviewer", maySpawn: false, briefing: "Read and comment only. Do not change files." },
  ];
  summary: BranchSummary = {
    branch: "side",
    commit: "3f9c1a2",
    into: "main",
    intoCommit: "9b01e44",
    total: 2,
    commits: [
      { id: "3f9c1a2", parents: ["1"], author: "Claude", email: "", date: "2026-03-01T10:00:00Z", subject: "Return the failing field" },
      { id: "1", parents: ["9b01e44"], author: "Claude", email: "", date: "2026-03-01T09:00:00Z", subject: "Read the field" },
    ],
    files: [{ path: "src/field.ts", added: 12, removed: 3 }],
  };
  /** What vcs.mergePreview and vcs.merge use for a checkout named here, in place of merge. */
  merges: Record<string, MergeState> = {};
  merge: MergeState = { branch: "side", commit: "3f9c1a2", subject: "Return the failing field", into: "main", intoCommit: "9b01e44", commits: 3, files: 4, added: 61, removed: 12, passed: 2, diff: "", diffFiles: [], uncommitted: "", uncommittedFiles: [] };
  #team: TeamState = { helpers: [], pending: [] };
  /**
   * The team, as team.tree gives it. As the host starts no helper past its
   * machine's limit, a team given with more running is refused.
   */
  get team(): TeamState {
    return this.#team;
  }
  set team(t: TeamState) {
    const cap = t.onComputer ?? 8;
    const running = t.helpers.filter((h) => h.state !== "exited").length;
    if (running > cap) throw new Error(`the fake host runs at most ${cap} helpers, as the host does, not ${running}`);
    this.#team = t;
  }
  /** What helpers returned, by the session that started them, as team.results gives it. */
  results = new Map<string, Result[]>();
  devices: Device[] = [];
  /** A stand-in for the host's QR code of text: a row of squares for each character. */
  qrOf(text: string): string[] {
    return [...text].map((c) => (c.charCodeAt(0) % 2 ? "10" : "01"));
  }

  /** remote.get's answer: the remote page as a QR code while remote access is on, and from minor 21 the default relay. */
  #remoteState(): RemoteState {
    const defaultRelay = this.minor >= 21 ? "https://remote.flockdeck.ai" : undefined;
    return { ...this.remote, clientQR: this.remote.enabled ? this.qrOf(this.remote.clientOrigin) : undefined, ...(defaultRelay && { defaultRelay }) };
  }

  /** How long a pairing link lasts, in ms. */
  pairingFor = 10 * 60_000;

  /** A device that opened the pairing link and waits to be verified, as the host tells the windows. */
  pairDevice(name: string): Device {
    const d: Device = { id: "d" + (this.devices.length + 1), name, role: "watch", pending: true, addedBy: "shell", addedAt: new Date().toISOString(), safetyCode: ["12345", "67890"], fingerprint: "f" + name };
    this.devices.push(d);
    this.emit("device.changed", { ...d, safetyCode: [] });
    return d;
  }

  /** A device paired by email: verified as Watch, with a safety code nobody has compared yet. */
  emailDevice(name: string): Device {
    const d: Device = { id: "d" + (this.devices.length + 1), name, role: "watch", addedBy: "email", addedAt: new Date().toISOString(), safetyCode: ["24680", "13579"], fingerprint: "f" + name, needsCode: true };
    this.devices.push(d);
    this.deviceNotices.push({ id: "n" + (this.deviceNotices.length + 1), kind: "email", deviceId: d.id, device: name, by: "email", at: d.addedAt });
    this.emit("device.changed", d);
    return d;
  }
  push: PushStatus = { key: "", self: "", devices: [] };
  audit: AuditEntry[] = [];
  terminals = new Map<string, Terminal & { output: string; input: string }>();
  #shells = new Map<string, string>(); // shell id -> project id
  changes = new Map<string, Change[]>();
  diffs = new Map<string, string>();
  /** The log, newest first, read logPage commits at a time. */
  commits: CommitInfo[] = [];
  /** The logs of other branches, by name. */
  branchCommits = new Map<string, CommitInfo[]>();
  logPage = 100;
  /** The files of each commit, by id. */
  commitFiles = new Map<string, CommitFile[]>();
  /** What vcs.blame answers, by path. */
  blames = new Map<string, BlameResult>();
  /** The parents vcs.lastCommit gives HEAD: none, as for a first commit, by default. */
  headParents: string[] = [];
  /** What vcs.lineLog answers for a path, and the lines last asked for. */
  lineLogs = new Map<string, LineLogResult>();
  lineLogAsked: { start: number; end: number } | undefined;
  /** The person's live templates. */
  templates: LiveTemplate[] = [];
  /** Run configurations, by project. */
  runs = new Map<string, RunConfig[]>();
  readonly debug = new FakeDebug({
    run: (projectId, id) => this.runs.get(projectId)?.find((r) => r.id === id),
    terminal: (projectId, title, cols, rows, text) => {
      const t = this.#terminal(title, cols, rows, text);
      this.#shells.set(t.id, projectId);
      return t;
    },
    print: (id, text) => {
      const t = this.terminals.get(id);
      if (t) t.output += text;
    },
    closeTerminal: (id) => this.terminals.delete(id),
    emit: (event, data) => this.emit(event, data),
  });
  readonly tests = new FakeTests({
    run: (projectId, id) => this.runs.get(projectId)?.find((r) => r.id === id),
    emit: (event, data) => this.emit(event, data),
  });
  /**
   * Files as a branch or commit has them, by ref and then by their name now.
   * from is their name at the ref after a rename. A ref not here names no
   * commit; a path not under it is missing there.
   */
  atRef = new Map<string, Map<string, { text: string; from?: string }>>();
  /** Files outside the project a language server pointed to, by absolute path, as lsp.external reads them. */
  external = new Map<string, string>();
  /** Where the host moved run configurations it could not read. */
  runsUnreadable: string | undefined;
  /** Draft review comments, with the checkout as the client named it. */
  comments: (ReviewComment & { checkout: string })[] = [];
  branches = ["main"];
  branch = "main";
  head = "1111111";
  /** The message of the commit at head. */
  headMessage = "first\n\nwith a body";
  /** The message of a merge under way, if there is one. */
  merging: string | undefined;
  /** An operation under way other than a merge, told to an Owner only. */
  operation: "cherry-pick" | "revert" | "rebase" | "bisect" | undefined;
  /** What vcs.compareBranches answers. */
  compared: CompareBranchesResult = { onlyA: [], onlyB: [] };
  /** What vcs.resetPreview answers. */
  resetPreview: ResetPreview = { branch: "main", commits: 1, unique: 1, files: [], filesTotal: 0 };
  /** Where the operation under way stopped, as vcs.status says it. */
  progress: OperationProgress | undefined;
  /** What vcs.bisect answers while operation is "bisect". */
  bisect: BisectState = { active: false, good: [], skipped: [], remaining: 0 };
  /** Where vcs.reset last moved the branch, and how. */
  resetTo: { commit: string; mode: string } | undefined;
  tags: Tag[] = [];
  /** The branch has moved on as well: a pull without a mode is refused. */
  diverged = false;
  /** Whole commit messages by id, for vcs.show; the subject otherwise. */
  bodies = new Map<string, string>();
  pushPlan: PushPlan = { branch: "main", remote: "origin", target: "main", commits: [], replaced: [] };
  /** Commits on the upstream already, refused by vcs.rebase until it is told to rewrite them. */
  pushedCommits = 0;
  /** Local branches for vcs.refs, beside branches; merged unless listed in unmerged. */
  unmerged = new Set<string>();
  remoteBranches: string[] = [];
  stashList: { id: string; message: string; date: string }[] = [];
  /** Dropped stashes and deleted tags, as git keeps their objects, by commit id or by what the tag held. */
  #dropped = new Map<string, { id: string; message: string; date: string }>();
  #deletedTags = new Map<string, Tag>();
  /** The shelves, newest first, with the changes each took out of the list. */
  shelfList: (Shelf & { took: Change[] })[] = [];
  /** Set to have vcs.unshelve say these files did not apply. */
  unshelveFails: string[] = [];
  /** Files a shelve leaves, as written while it was made (minor 17). */
  shelveLeft: string[] = [];
  /** The conflicted paths that are submodules. */
  submodules = new Set<string>();
  /** What vcs.worktreeDiff lists between two commits. */
  commitsFiles: CommitFile[] = [];
  /** What vcs.worktreeDiff lists. */
  worktreeFiles: { path: string; from?: string; status: string }[] = [];
  /** Files an operation stops on, as conflicts. */
  stopOn: string[] = [];
  ahead = 0;
  behind = 0;
  earlier: { conversationId: string; title: string; updatedAt: string }[] = [];
  /** What was said in each conversation, by its id, for sessions.search and sessions.transcript. */
  transcripts = new Map<string, string>();
  /** The messages of each conversation, by its id, for sessions.turns, read pageTurns at a time. */
  turns = new Map<string, Turn[]>();
  pageTurns = 200;
  pushError: string | undefined;
  /** A setting that makes a push need confirmation. */
  pushRisk: string | undefined;
  pullError: string | undefined;
  notGit = false;
  /** An index.lock a stopped git left, as vcs.status tells it. */
  staleLock = false;
  /**
   * A project folder that holds these repositories rather than being one.
   * Each is reached by its folder, a checkout under the project's root, and
   * has the changes repoChanges keeps by that folder.
   */
  repos: Repo[] | undefined;
  repoChanges = new Map<string, Change[]>();
  /** Commits each repository's folder has to push. */
  repoAhead = new Map<string, number>();
  /** The repository folders whose branch has no upstream yet: a push publishes it. */
  repoNewBranch = new Set<string>();
  /** Methods answered only after this many ms, as a host running git would. */
  took = new Map<string, number>();
  /** Every request received, newest last. */
  calls: { method: string; params: any }[] = [];
  /** Methods whose calls wait for release(), as a slow host's would. */
  holding = new Set<string>();
  #held: (() => void)[] = [];

  /** Answers the calls held so far, and holds no more. */
  release(): void {
    this.holding.clear();
    for (const answer of this.#held.splice(0)) answer();
  }
  /** What a window last said it shows, by push.showing. */
  showing: string[] | undefined;
  /** Methods that fail with unavailable, as a host that is busy or going away. */
  failing = new Set<string>();
  /** Methods the machine refuses, with what it says, as it does for what is there (a push with no remote). */
  refusing = new Map<string, { code: Code; message: string; reason?: Reason }>();
  #links = new Set<Link>();
  #streams = new Map<number, { link: Link; up?: Up; term?: string }>();
  #nextStream = 1;
  #nextId = 1;

  /** What the language server was last given, by path. */
  synced = new Map<string, string>();
  /** Each file's structure, by path. The symbol search looks through them too. */
  symbols = new Map<string, LSPDocumentSymbol[]>();
  /** What sessions.preview says a start would be refused for, if anything. */
  previewNote: string | undefined;
  /** What the host says when a start would leave too little memory; undefined for plenty. */
  lowMemory: string | undefined;
  lspState: LSPServer["state"] = "running";
  /** What lsp.willMove answers, or a refusal it throws; none by default. */
  moveEdits: LSPAction | Error | undefined;
  /** How many times inlay hints were asked for. */
  hintsAsked = 0;

  addProject(name: string, root: string, files: Record<string, string> = {}): Project {
    const p = { id: "p" + this.#nextId++, name, root, openedAt: new Date().toISOString() };
    this.projects.push(p);
    this.files.set(p.id, new Map(Object.entries(files).map(([k, v]) => [k, { text: v, version: 1 }])));
    return p;
  }

  providerList(): { providers: Provider[]; presets: ProviderPreset[] } {
    return {
      providers: [{ id: "anthropic", name: "Anthropic", kind: "anthropic" }, ...this.providers],
      presets: [
        { id: "ollama", name: "Local (Ollama)", provider: { id: "", name: "Local (Ollama)", kind: "ollama", contextLength: 65536, kvCacheType: "q8_0", parallel: 1, idleTimeout: "10m", port: 11435 } },
        ...(this.minor >= 22
          ? [
              {
                id: "mlxasm",
                name: "mlx-asm (local)",
                ...(this.mlxasmUnavailable && { unavailable: this.mlxasmUnavailable }),
                provider: { id: "", name: "mlx-asm (local)", kind: "mlxasm" as const, model: "qwen4-35b-a3b", contextLength: 65536, draftCount: 7, idleTimeout: "10m", port: 11436 },
              },
            ]
          : []),
        { id: "service", name: "Anthropic-compatible service", provider: { id: "", name: "Anthropic-compatible service", kind: "custom" } },
      ],
    };
  }

  /** Why the machine cannot run mlx-asm, as a host other than on a Mac says in its preset; "" for none. */
  mlxasmUnavailable = "";

  /** Sets the sign-in's limit and tells the windows, as the host does. */
  setLimits(l: Limits): void {
    this.limits = l;
    this.emit("limits.changed", l);
  }

  /** Sets an Ollama provider's status and tells the windows, as the host does when its server changes. */
  setProviderStatus(st: ProviderStatus): void {
    this.providerStates.set(st.id, st);
    this.emit("provider.status", st);
  }

  /** What providers.status says of the provider with id. */
  providerStatus(id: string): ProviderStatus {
    const x = this.providers.find((q) => q.id === id);
    if (!x) throw new HostError("not_found", "that provider is gone");
    if (x.kind !== "ollama" && x.kind !== "mlxasm") return { id };
    return this.providerStates.get(id) ?? { id, state: "stopped" };
  }

  /** The projects and roles that name the provider with id, which keep it from being removed. */
  providerNamedBy(id: string): string[] {
    return [...this.projects.filter((x) => x.provider === id).map((x) => `the project ${x.name}`), ...this.roles.filter((r) => r.provider === id).map((r) => `the role ${r.name}`)];
  }

  /** Refuses a provider that is gone or whose server does not answer, as a start or a test on it is. */
  checkProvider(id: string): void {
    const x = this.providers.find((q) => q.id === id);
    if (!x) throw new HostError("not_found", "that provider is gone; choose another");
    if (this.unreachable.has(id)) throw new HostError("unavailable", `${x.name} is not reachable at ${x.baseUrl ?? "its address"}. Check that its server is running.`);
  }

  addSession(projectId: string, name: string, extra: Partial<Session> = {}): Session {
    const id = "s" + this.#nextId++;
    const term = this.#terminal(name, 80, 24, `claude: ${name}\r\n> `);
    const s: Session = {
      id, conversationId: "c-" + id, projectId, checkout: this.projects.find((p) => p.id === projectId)?.root ?? "",
      name, state: "idle", stateSince: new Date().toISOString(), background: 0, startedBy: "user", launchId: "l1",
      termId: term.id, filesTouched: [], ...extra,
    };
    this.sessions.push(s);
    return s;
  }

  /** Kept versions of files, by project, oldest first. */
  history = new Map<string, { entry: HistoryEntry; text: string }[]>();
  #nextVersion = 1;

  /** Keeps a version of a file, as the host does when it changes. */
  keep(projectId: string, path: string, text: string, by: HistoryAuthor = { kind: "" }, at = new Date(), restored = false): HistoryEntry {
    const entry: HistoryEntry = { id: String(this.#nextVersion++), path, at: at.toISOString(), by, size: utf8(text).length, ...(restored && { restored }) };
    const list = this.history.get(projectId) ?? [];
    list.push({ entry, text });
    this.history.set(projectId, list);
    return entry;
  }

  /** Changes a file as something outside the client would. */
  touch(projectId: string, path: string, content: string): void {
    const files = this.files.get(projectId)!;
    files.set(path, { text: content, version: (files.get(path)?.version ?? 0) + 1 });
    this.emit("files.changed", { projectId, paths: [path] });
  }

  setSession(id: string, patch: Partial<Session>): void {
    const s = this.sessions.find((x) => x.id === id)!;
    Object.assign(s, patch, { stateSince: new Date().toISOString() });
    // A move waiting for the turn happens once the session is at its prompt.
    const to = s.movingTo === "anthropic" ? { id: "anthropic" } : this.providers.find((x) => x.id === s.movingTo);
    if (to && (s.state === "idle" || s.state === "finished")) this.#move(s, to);
    this.emit("session.changed", { ...s });
  }

  /** Moves s onto the provider to, starting it again, as sessions.moveTo does. */
  #move(s: Session, to: { id: string; model?: string }): void {
    const leaving = (s.provider ?? "anthropic") === "anthropic" && (s.state === "limited" || this.limits.limited);
    const movedFrom = to.id === "anthropic" ? undefined : leaving ? "anthropic" : s.movedFrom;
    Object.assign(s, { provider: to.id, model: to.model, state: "starting", limit: undefined, movedFrom, movingTo: undefined });
  }

  output(termId: string, data: string): void {
    const t = this.terminals.get(termId)!;
    // The host keeps what a replay can carry, as the fake does.
    t.output = (t.output + data).slice(-TermReplaySize);
    for (const [id, s] of this.#streams) if (s.term === termId) this.#send(s.link, id, utf8(data));
  }

  /** The events each connected client named with events.want, undefined for one that named none. */
  get wanted(): (ReadonlySet<string> | undefined)[] {
    return [...this.#links].filter((l) => l.open).map((l) => l.wants);
  }

  emit<E extends keyof Events>(event: E, data: Events[E]): void {
    for (const link of this.#links) {
      if (!link.greeted) continue;
      if (!link.wants || link.wants.has(event)) this.#control(link, { event, data });
      else if (link.unsent.push({ event, data }) > 500) link.unsent.shift();
    }
  }

  setRequest(id: string, patch: Partial<PendingRequest>): void {
    const r = this.requests.find((x) => x.id === id)!;
    Object.assign(r, patch);
    this.emit("request.changed", { ...r });
  }

  /** Leaves every connection open on the window's side and answering nothing, as one is after a phone slept. */
  goSilent(): void {
    for (const link of this.#links) link.dead = true;
  }

  /** Drops every connection. */
  disconnect(): void {
    for (const link of [...this.#links]) this.#drop(link);
  }

  /** Stops an operation on stopOn: those files become the project's conflicts. */
  /** A merge into the project folder is blocked while one is under way there, as the host blocks it. */
  #underWay(merge: MergeState): MergeState {
    if (merge.blocked || this.merging === undefined) return merge;
    return { ...merge, blocked: `A merge is already under way in ${merge.into}; commit it or abort it first.` };
  }

  #stop(projectId: string) {
    const files = this.stopOn.map((path) => ({ path, ours: true, theirs: true }));
    this.changes.set(projectId, files.map((f) => ({ path: f.path, index: "U", worktree: "U", conflict: true })));
    return files;
  }

  connect: Connect = (handlers) => {
    const link: Link = { handlers, open: true, greeted: false, unsent: [], credit: new Map(), queued: new Map(), ending: new Set(), sent: new Map() };
    queueMicrotask(() => {
      if (this.down || this.refuseToken) {
        link.open = false;
        return handlers.close(this.refuseToken);
      }
      this.#links.add(link);
      handlers.open();
    });
    return {
      send: (bytes) => queueMicrotask(() => link.open && !link.dead && this.#receive(link, bytes.slice())),
      // A dead socket's close never gets an answer.
      close: () => (link.dead ? ((link.open = false), this.#links.delete(link)) : this.#drop(link)),
    };
  };

  #drop(link: Link): void {
    if (!link.open) return;
    link.open = false;
    this.#links.delete(link);
    for (const [id, s] of this.#streams) if (s.link === link) this.#streams.delete(id);
    queueMicrotask(() => link.handlers.close(false));
  }

  #deliver(link: Link, bytes: Uint8Array<ArrayBuffer>): void {
    queueMicrotask(() => link.open && link.handlers.message(bytes));
  }

  /** How many answers were "same", left out because the window held them. */
  same = 0;
  /** How many answers were sent as a patch to one the window held. */
  patched = 0;
  /** Changes each patch after its check is made, as a host's bug would. */
  spoilPatch?: (p: Patch) => void;

  #control(link: Link, msg: unknown): void {
    if ((msg as { same?: boolean }).same) this.same++;
    if ((msg as { patch?: unknown }).patch) this.patched++;
    this.#deliver(link, encodeFrame(FrameControl, 0, utf8(JSON.stringify(msg))));
  }

  #send(link: Link, id: number, bytes: Uint8Array): void {
    let q = link.queued.get(id);
    if (!q) link.queued.set(id, (q = []));
    for (let at = 0; at < bytes.length; at += MaxData) q.push(bytes.slice(at, at + MaxData));
    this.#flush(link, id);
  }

  #flush(link: Link, id: number): void {
    const q = link.queued.get(id) ?? [];
    let credit = link.credit.get(id) ?? StreamWindow;
    while (q.length > 0 && q[0]!.length <= credit) {
      const chunk = q.shift()!;
      credit -= chunk.length;
      this.#deliver(link, encodeFrame(FrameData, id, chunk));
    }
    link.credit.set(id, credit);
    if (q.length === 0 && link.ending.delete(id)) this.#deliver(link, encodeFrame(FrameClose, id));
  }

  /** Ends a terminal's process: its streams end, and the terminal stays until it is closed. */
  exit(termId: string): void {
    for (const [id, s] of this.#streams) if (s.term === termId) this.#end(s.link, id);
  }

  /** Closes a terminal as the host does: its streams end and it is forgotten. */
  #closeTerminal(termId: string | undefined): void {
    if (!termId) return;
    this.terminals.delete(termId);
    this.exit(termId);
  }

  #end(link: Link, id: number): void {
    link.ending.add(id);
    this.#flush(link, id);
  }

  #reset(link: Link, id: number, e: HostError): void {
    this.#deliver(link, encodeFrame(FrameReset, id, utf8(JSON.stringify({ code: e.code, message: e.message, detail: e.detail, reason: e.reason }))));
    this.#streams.delete(id);
  }

  #receive(link: Link, bytes: Uint8Array<ArrayBuffer>, waited = false): void {
    const f = decodeFrame(bytes);
    if (!f) return this.#drop(link);
    if (f.type === FrameControl) {
      const { id, method, params, have } = JSON.parse(text(f.payload));
      if (this.holding.has(method)) return void this.#held.push(() => this.#receive(link, bytes));
      const wait = this.took.get(method);
      if (wait && !waited) return void setTimeout(() => this.#receive(link, bytes, true), wait);
      this.calls.push({ method, params });
      try {
        if (!link.greeted && method !== "hello") throw new HostError("invalid", "hello comes first");
        const need = (methodRoles as Record<string, Role>)[method];
        if (need === undefined) throw new HostError("invalid", "No such method");
        if (need === "owner" && this.role !== "owner") throw this.#refusal("forbidden", "This device can only watch", "watch_only");
        if (this.failing.has(method)) throw new HostError("unavailable", "The machine is busy");
        const refused = this.refusing.get(method);
        if (refused) throw refused.reason ? this.#refusal(refused.code, refused.message, refused.reason) : new HostError(refused.code, refused.message);
        // A stream is only written to after the response that names it.
        const after: (() => void)[] = [];
        const result = this.#method(link, method, params ?? {}, after);
        const msg = answer(link, id, `${method} ${JSON.stringify(params)}`, result, have, this.spoilPatch);
        // A patch's check takes a moment; nothing it answers opens a stream.
        if (msg instanceof Promise) void msg.then((m) => this.#control(link, m));
        else this.#control(link, msg);
        after.forEach((a) => a());
      } catch (e) {
        const err = e instanceof HostError ? e : new HostError("internal", String(e));
        this.#control(link, { id, error: { code: err.code, message: err.message, detail: err.detail, reason: err.reason } });
      }
      return;
    }
    if (f.type === FrameWindow) {
      const n = new DataView(f.payload.buffer, f.payload.byteOffset).getUint32(0);
      link.credit.set(f.stream, (link.credit.get(f.stream) ?? StreamWindow) + n);
      return this.#flush(link, f.stream);
    }
    const s = this.#streams.get(f.stream);
    if (!s) return;
    if (f.type === FrameData && s.up) {
      s.up.parts.push(f.payload.slice());
      this.#deliver(link, windowFrame(f.stream, f.payload.length));
    } else if (f.type === FrameClose && s.up) {
      const all = new Uint8Array(s.up.parts.reduce((n, p) => n + p.length, 0));
      s.up.parts.reduce((at, p) => (all.set(p, at), at + p.length), 0);
      try {
        if (all.length !== s.up.size) throw new HostError("invalid", "Wrong size");
        s.up.finish(all);
        this.#end(link, f.stream);
      } catch (e) {
        this.#reset(link, f.stream, e as HostError);
      }
    } else if (f.type === FrameReset) {
      this.#streams.delete(f.stream);
      link.queued.delete(f.stream);
    }
  }

  #terminal(title: string, cols: number, rows: number, output = "$ "): Terminal & { output: string; input: string } {
    const t = { id: "t" + this.#nextId++, title, cols, rows, output, input: "" };
    this.terminals.set(t.id, t);
    return t;
  }

  #newestKept(projectId: string, path: string): string | undefined {
    return (this.history.get(projectId) ?? []).findLast((v) => v.entry.path === path)?.text;
  }

  #newestEntry(projectId: string, path: string): HistoryEntry | undefined {
    return (this.history.get(projectId) ?? []).findLast((v) => v.entry.path === path)?.entry;
  }

  /** The word at a place of a file, as the editor or the disk has it. */
  #wordAt(projectId: string, path: string, line: number, character: number): { text: string; range: LSPRange } | undefined {
    const text = this.synced.get(path) ?? this.#project(projectId).get(path)?.text ?? "";
    const l = text.split("\n")[line] ?? "";
    for (const m of l.matchAll(/\w+/g)) {
      if (m.index <= character && character <= m.index + m[0].length) return { text: m[0], range: { start: { line, character: m.index }, end: { line, character: m.index + m[0].length } } };
    }
    return undefined;
  }

  #project(id: string): Map<string, FakeFile> {
    const files = this.files.get(id);
    if (!files) throw new HostError("not_found", "No such project");
    return files;
  }

  /** Each project's scratch files, which the files methods reach with checkout "scratch". */
  scratch = new Map<string, Map<string, FakeFile>>();

  // The files a request names: the project's, or its scratch files.
  #folder(p: { projectId: string; checkout?: string }): Map<string, FakeFile> {
    const files = this.#project(p.projectId);
    if (p.checkout !== ScratchCheckout) return files;
    let kept = this.scratch.get(p.projectId);
    if (!kept) this.scratch.set(p.projectId, (kept = new Map()));
    return kept;
  }

  #download(link: Link, content: string, after: (() => void)[]): number {
    const stream = this.#nextStream++;
    this.#streams.set(stream, { link });
    after.push(() => {
      this.#send(link, stream, utf8(content));
      this.#end(link, stream);
    });
    return stream;
  }

  #upload(link: Link, size: number, finish: (bytes: Uint8Array) => void): number {
    const stream = this.#nextStream++;
    this.#streams.set(stream, { link, up: { size, parts: [], finish } });
    return stream;
  }

  #method(link: Link, method: string, p: any, after: (() => void)[]): unknown {
    const session = () => {
      const s = this.sessions.find((x) => x.id === p.id);
      if (!s) throw new HostError("not_found", "No such session");
      return s;
    };
    const terminal = () => {
      const t = this.terminals.get(p.id);
      if (!t) throw new HostError("not_found", "No such terminal");
      return t;
    };
    // In a folder of repositories, the one a request names by its folder.
    const inRepo = () => {
      const root = this.projects.find((x) => x.id === p.projectId)?.root ?? "";
      const at = p.checkout ?? "";
      const r = this.repos?.find((x) => (p.repo ? x.path === p.repo : at === `${root}/${x.path}`));
      if (!r) throw this.#refusal("not_found", "this folder is not a git repository", "not_repo");
      return { repo: r, checkout: at || `${root}/${r.path}` };
    };
    const status = () => {
      if (this.notGit) throw this.#refusal("not_found", "this folder is not a git repository", "not_repo");
      if (this.repos) {
        const { repo, checkout } = inRepo();
        const changes = this.repoChanges.get(checkout) ?? [];
        return { checkout: { path: checkout, branch: repo.branch, projectId: p.projectId, dirty: changes.length > 0, ahead: this.repoAhead.get(checkout) ?? 0, behind: 0, ...(this.repoNewBranch.has(checkout) ? { newBranch: true } : {}) }, head: "h-" + repo.path, changes };
      }
      return {
        checkout: {
          path: p.checkout ?? this.projects.find((x) => x.id === p.projectId)?.root ?? "", branch: this.branch,
          projectId: p.projectId, dirty: (this.changes.get(p.projectId)?.length ?? 0) > 0, ahead: this.ahead, behind: this.behind,
        },
        head: this.head,
        changes: this.changes.get(p.projectId) ?? [],
        ...(this.staleLock && this.role === "owner" && this.minor >= 13 && { staleLock: true }),
        ...(this.merging !== undefined && { merging: true, mergeMessage: this.merging }),
        ...(this.operation && this.role === "owner" && { operation: this.operation }),
        ...(this.operation && this.progress && this.role === "owner" && { progress: this.progress }),
      };
    };
    if (this.minor < 1 && (method === "term.rename" || method === "lsp.external")) throw new HostError("invalid", `unknown method ${method}`);
    if (this.minor < 2 && (method.startsWith("providers.") || method === "settings.setProvider")) throw new HostError("invalid", `unknown method ${method}`);
    if (this.minor < 13 && method === "vcs.unlock") throw new HostError("invalid", `unknown method ${method}`);
    if (this.minor < 12 && method === "vcs.init") throw new HostError("invalid", `unknown method ${method}`);
    if (this.minor < 3 && (method === "limits.get" || method === "sessions.moveTo")) throw new HostError("invalid", `unknown method ${method}`);
    if (this.minor < 7 && method === "files.find") throw new HostError("invalid", `unknown method ${method}`);
    if (this.minor < 4 && method === "events.want") throw new HostError("invalid", `unknown method ${method}`);
    if (this.minor < 23 && method === "limits.clear") throw new HostError("invalid", `unknown method ${method}`);
    if (this.minor < 15 && method === "providers.cancelPull") throw new HostError("invalid", `unknown method ${method}`);
    // A field an older host does not know is dropped, as Go's JSON drops it.
    if (this.minor < 16 && method === "vcs.worktreeDiff" && p.from) p = { ...p, from: undefined };
    if (method.startsWith("debug.")) return this.debug.answer(method, p);
    if (method.startsWith("tests.")) return this.tests.answer(method, p);
    switch (method) {
      case "hello":
        link.greeted = true;
        return { major: Major, minor: this.minor, version: this.version, role: this.role, machine: this.machine };
      case "events.want":
        link.wants = new Set(p.events);
        // What it now names goes ahead of the answer.
        for (const e of link.unsent) if (link.wants.has(e.event)) this.#control(link, e);
        link.unsent = link.unsent.filter((e) => !link.wants!.has(e.event));
        return {};
      case "projects.list":
        return { projects: this.projects };
      case "files.browse": {
        const path = p.path || this.home;
        const folders = this.folders[path];
        if (!folders) throw new HostError("not_found", "there is no folder at that path");
        return { path, parent: path === "/" ? undefined : path.replace(/\/[^/]*$/, "") || "/", folders };
      }
      case "projects.open": {
        const known = this.projects.find((x) => x.root === p.path);
        if (known) return known;
        // As the host does, a closed project comes back with its id, and so its sessions.
        const closed = this.#closed.find((x) => x.root === p.path);
        if (closed) {
          this.#closed = this.#closed.filter((x) => x !== closed);
          this.projects.push(closed);
          return closed;
        }
        if (!/^(\/|~|[A-Za-z]:)/.test(p.path) || p.path.includes("missing")) throw new HostError("not_found", `No folder at ${p.path}`);
        return this.addProject(p.path.replace(/[\\/]+$/, "").split(/[\\/]/).pop()!, p.path);
      }
      case "projects.closed":
        return { projects: this.#closed };
      case "projects.rename": {
        const x = this.projects.find((y) => y.id === p.id)!;
        x.name = p.name;
        return x;
      }
      case "projects.close":
        this.#closed.push(...this.projects.filter((x) => x.id === p.id));
        this.projects = this.projects.filter((x) => x.id !== p.id);
        return {};
      case "files.tree": {
        if (this.gone.has(p.projectId)) throw new HostError("not_found", "there is nothing at that path");
        const prefix = p.path ? p.path + "/" : "";
        const entries = new Map<string, Entry>();
        for (const [path, f] of this.#folder(p)) {
          if (!path.startsWith(prefix) || path === prefix) continue;
          const [name, ...rest] = path.slice(prefix.length).split("/");
          entries.set(name!, { name: name!, kind: rest.length ? "dir" : "file", size: rest.length ? 0 : f.text.length });
        }
        const sorted = [...entries.values()].sort((a, b) => Number(a.kind !== "dir") - Number(b.kind !== "dir") || a.name.localeCompare(b.name));
        return { entries: sorted.slice(0, this.treeLimit), truncated: sorted.length > this.treeLimit };
      }
      case "files.download":
      case "files.read": {
        const f = this.#folder(p).get(p.path);
        if (!f) throw new HostError("not_found", `${p.path} is gone`);
        const size = utf8(f.text).length;
        if (size > 5 << 20) throw new HostError("too_large", "Too large to edit");
        if (p.have && p.have === String(f.version)) return { stream: 0, version: p.have, size, same: true };
        return { stream: this.#download(link, f.text, after), version: String(f.version), size };
      }
      case "files.write":
        return {
          stream: this.#upload(link, p.size, (bytes) => {
            const files = this.#folder(p);
            const now = files.get(p.path);
            if ((now ? String(now.version) : "") !== p.expectedVersion) throw new HostError("conflict", "The file changed on disk");
            // Local history keeps the version before and the one written, as the host does.
            if (now && this.#newestKept(p.projectId, p.path) !== now.text) this.keep(p.projectId, p.path, now.text);
            files.set(p.path, { text: text(bytes), version: (now?.version ?? 0) + 1 });
            this.keep(p.projectId, p.path, text(bytes), { kind: "you" });
            this.emit("files.changed", { projectId: p.projectId, ...(p.checkout ? { checkout: p.checkout } : {}), paths: [p.path] });
          }),
        };
      // Plain text only, matched as typed; the host's own tests cover the rest.
      case "files.replacePreview":
        return {
          files: [...this.#project(p.projectId)]
            .filter(([path, f]) => !path.endsWith("/") && f.text.includes(p.query))
            .map(([path, f]) => ({
              path,
              version: String(f.version),
              matches: f.text.split("\n").flatMap((line, n) =>
                line.split(p.query).slice(1).map((_, i, rest) => {
                  const before = line.split(p.query).slice(0, i + 1).join(p.query);
                  return { line: n + 1, col: before.length + 1, before, text: p.query, after: rest.slice(i).join(p.query), with: p.replacement };
                }),
              ),
            })),
          truncated: false,
        };
      case "files.replace": {
        const files = this.#project(p.projectId);
        const replaced: ReplacedFile[] = [];
        const refused: { path: string; reason: string }[] = [];
        for (const pick of p.files as { path: string; version: string; matches: number[] }[]) {
          const f = files.get(pick.path);
          if (!f || String(f.version) !== pick.version) {
            refused.push({ path: pick.path, reason: "it changed since the preview" });
            continue;
          }
          let i = 0;
          const next = f.text.split(p.query).reduce((out, part, j) => (j === 0 ? part : out + (pick.matches.includes(i++) ? p.replacement : p.query) + part), "");
          // Local history keeps the file either side, as the host does, and the result names both.
          const before = this.#newestKept(p.projectId, pick.path) === f.text ? this.#newestEntry(p.projectId, pick.path)! : this.keep(p.projectId, pick.path, f.text);
          this.touch(p.projectId, pick.path, next);
          const after = this.keep(p.projectId, pick.path, next, { kind: "you" });
          replaced.push({ path: pick.path, count: pick.matches.length, before: before.id, after: after.id });
        }
        return { replaced, refused };
      }
      case "files.names":
        return { paths: [...this.#project(p.projectId).keys()].filter((k) => !k.endsWith("/")).sort(), truncated: false };
      // As the host does, these refuse a project it does not have.
      case "files.watch":
        this.#project(p.projectId);
        return {};
      // A server that finds "oops" wrong and fixes it to "ok".
      case "lsp.status":
        return { servers: [], files: [] };
      case "lsp.sync": {
        this.synced.set(p.path, p.text);
        const language = p.path.endsWith(".go") ? "go" : p.path.endsWith(".py") ? "python" : "typescript";
        const server = { projectId: p.projectId, checkout: p.checkout, language, state: this.lspState, server: "fake" };
        const diagnostics = p.text.split("\n").flatMap((line: string, i: number) =>
          line.includes("oops")
            ? [{ range: { start: { line: i, character: line.indexOf("oops") }, end: { line: i, character: line.indexOf("oops") + 4 } }, severity: 1, message: "oops is not defined" }]
            : [],
        );
        after.push(() => this.emit("lsp.diagnostics", { projectId: p.projectId, checkout: p.checkout, language, path: p.path, diagnostics }));
        return { server };
      }
      case "lsp.close":
        this.synced.delete(p.path);
        return {};
      case "lsp.hover":
        return { text: "const oops: never" };
      case "lsp.external": {
        const text = this.external.get(p.path);
        if (text === undefined) throw new HostError("forbidden", "only a file a language server pointed to can be shown");
        return { text };
      }
      case "lsp.definition":
        // A place at character 9 has two definitions.
        if (p.character === 9) {
          const two = [1, 3].map((line) => ({ path: p.path, external: false, range: { start: { line, character: 0 }, end: { line, character: 4 } }, preview: `definition ${line}` }));
          return { locations: two, truncated: false };
        }
      // falls through
      case "lsp.references":
        return { locations: [{ path: p.path, external: false, range: { start: { line: 1, character: 2 }, end: { line: 1, character: 4 } }, preview: "the line" }], truncated: false };
      case "lsp.implementation":
        return { locations: [5, 7].map((line) => ({ path: p.path, external: false, range: { start: { line, character: 0 }, end: { line, character: 4 } }, preview: `implementation ${line}` })), truncated: false };
      case "lsp.typeDefinition":
        return { locations: [{ path: p.path, external: false, range: { start: { line: 2, character: 0 }, end: { line: 2, character: 4 } }, preview: "the type" }], truncated: false };
      case "lsp.hierarchy": {
        // What is at line n has one item under it, at line n + 1.
        const at = (line: number, name: string) => ({ name, kind: "function", location: { path: p.path, external: false, range: { start: { line, character: 0 }, end: { line, character: 4 } }, preview: `line ${line}` } });
        return { item: at(p.line, `f${p.line}`), items: [at(p.line + 1, `${p.kind} f${p.line + 1}`)], truncated: false };
      }
      case "lsp.codeActions": {
        const range = { start: p.range.start, end: { line: p.range.start.line, character: p.range.start.character + 4 } };
        const actions: LSPAction[] = [{ title: "Replace with ok", kind: "quickfix", files: [{ path: p.path, edits: [{ range, newText: "ok" }] }] }];
        // A selection can be extracted, as a refactoring.
        const { start, end } = p.range;
        if (start.line !== end.line || start.character !== end.character) {
          actions.push({ title: "Extract to constant", kind: "refactor.extract.constant", files: [{ path: p.path, edits: [{ range: p.range, newText: "extracted" }] }] });
        }
        // Tidying the imports sorts the file's first lines that are imports.
        const lines = (this.synced.get(p.path) ?? this.#project(p.projectId).get(p.path)?.text ?? "").split("\n");
        const n = lines.findIndex((l) => !l.startsWith("import "));
        const imports = lines.slice(0, n < 0 ? lines.length : n);
        const sorted = [...imports].sort();
        if (sorted.some((l, i) => l !== imports[i])) {
          const whole = { start: { line: 0, character: 0 }, end: { line: imports.length, character: 0 } };
          actions.push({ title: "Organize imports", kind: "source.organizeImports", files: [{ path: p.path, edits: [{ range: whole, newText: sorted.map((l) => l + "\n").join("") }] }] });
        }
        return { actions };
      }
      case "lsp.completion":
        return {
          items: [
            { label: "oops", text: "oops", resolve: 1 },
            { label: "okay", detail: "const okay", text: "this.okay", edit: { range: { start: { line: p.line, character: 0 }, end: { line: p.line, character: p.character } }, newText: "this.okay" } },
          ],
          incomplete: false,
          list: 1,
        };
      case "lsp.completionDoc":
        return p.list === 1 && p.item === 1 ? { doc: "oops is a word for a slip.", detail: "const oops" } : {};
      // A rename changes the word at the place wherever it is a whole word,
      // in every file of the project.
      case "lsp.prepareRename": {
        const word = this.#wordAt(p.projectId, p.path, p.line, p.character);
        if (!word) throw new HostError("not_found", "there is nothing here to rename");
        return { range: word.range, placeholder: "" };
      }
      case "lsp.rename": {
        const word = this.#wordAt(p.projectId, p.path, p.line, p.character);
        if (!word) throw new HostError("not_found", "there is nothing here to rename");
        const files = [...this.#project(p.projectId)]
          .filter(([path]) => !path.endsWith("/"))
          .map(([path, f]) => {
            const lines = (this.synced.get(path) ?? f.text).split("\n");
            const edits = lines.flatMap((line, i) =>
              [...line.matchAll(new RegExp(`\\b${word.text}\\b`, "g"))].map((m) => ({ range: { start: { line: i, character: m.index }, end: { line: i, character: m.index + word.text.length } }, newText: p.newName })),
            );
            return { path, edits };
          })
          .filter((f) => f.edits.length)
          .sort((a, b) => a.path.localeCompare(b.path));
        return { title: `Rename to ${p.newName}`, files };
      }
      // A call is "name(": its signature has two parameters, a and b.
      case "lsp.signatureHelp": {
        const line = (this.synced.get(p.path) ?? "").split("\n")[p.line] ?? "";
        const open = line.slice(0, p.character).lastIndexOf("(");
        if (open < 0 || line.slice(open, p.character).includes(")")) return { signatures: [], active: 0, parameter: 0 };
        const commas = line.slice(open, p.character).split(",").length - 1;
        return { signatures: [{ label: "add(a: number, b: number): number", doc: "Adds two numbers.", params: [{ start: 4, end: 13 }, { start: 15, end: 24 }] }], active: 0, parameter: commas };
      }
      // A type after each "let x".
      case "lsp.inlayHints": {
        this.hintsAsked++;
        const lines = (this.synced.get(p.path) ?? "").split("\n");
        return {
          hints: lines.flatMap((line, i) => {
            const m = /let (\w+)/.exec(line);
            return m && i >= p.range.start.line && i <= p.range.end.line ? [{ position: { line: i, character: m.index + m[0].length }, label: ": number", kind: "type", padLeft: false }] : [];
          }),
        };
      }
      case "lsp.format": {
        // Takes the spaces off the ends of lines.
        const lines = (this.synced.get(p.path) ?? "").split("\n");
        const edits = lines.flatMap((line: string, i: number) => {
          const kept = line.trimEnd().length;
          return kept < line.length ? [{ range: { start: { line: i, character: kept }, end: { line: i, character: line.length } }, newText: "" }] : [];
        });
        return { edits };
      }
      case "lsp.folds":
        return { folds: [] };
      case "lsp.symbols":
        return { symbols: this.symbols.get(p.path) ?? [], truncated: false };
      case "lsp.workspaceSymbols": {
        const found: LSPSymbol[] = [];
        const look = (path: string, list: LSPDocumentSymbol[], container?: string) => {
          for (const s of list) {
            if (s.name.toLowerCase().includes(p.query.toLowerCase())) {
              found.push({ name: s.name, kind: s.kind, ...(container ? { container } : {}), location: { path, range: s.selection, external: false, preview: "" } });
            }
            look(path, s.children ?? [], s.name);
          }
        };
        for (const [path, list] of this.symbols) look(path, list);
        return { symbols: found.slice(0, p.limit || 100), truncated: found.length > (p.limit || 100) };
      }
      case "lsp.restart":
        return {};
      case "files.find": {
        if (this.gone.has(p.projectId)) throw new HostError("not_found", "there is nothing at that path");
        // The letters of the query in order, whatever their case.
        const inOrder = (path: string) => {
          let at = 0;
          return [...p.query.toLowerCase()].every((c) => (at = path.toLowerCase().indexOf(c, at) + 1) > 0);
        };
        const paths = [...this.#project(p.projectId).keys()].filter((k) => !k.endsWith("/") && inOrder(k)).sort();
        return { stream: this.#download(link, paths.map((k) => JSON.stringify(k) + "\n").join(""), after) };
      }
      case "files.search": {
        const hits: string[] = [];
        let source = p.regex ? p.query : p.query.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
        if (p.wholeWord) source = `\\b(?:${source})\\b`;
        let re: RegExp;
        try {
          re = new RegExp(source, p.caseSensitive ? "" : "i");
        } catch (e) {
          throw new HostError("invalid", `the pattern is not valid: ${(e as Error).message}`);
        }
        for (const [path, f] of this.#project(p.projectId)) {
          f.text.split("\n").forEach((line, i) => {
            const col = line.search(re);
            if (col >= 0 && hits.length < 500) hits.push(JSON.stringify({ path, line: i + 1, col: col + 1, text: line }) + "\n");
          });
        }
        return { stream: this.#download(link, hits.join(""), after) };
      }
      case "files.todos": {
        // The host's pattern: a word of the setting after a comment's start.
        const re = new RegExp(`(?://|/\\*|^\\s*\\*|#|--|<!--).*?\\b(${this.settings.todo.join("|")})\\b`);
        const hits: string[] = [];
        for (const [path, f] of this.#project(p.projectId)) {
          f.text.split("\n").forEach((line, i) => {
            const m = re.exec(line);
            if (m && hits.length < 500) hits.push(JSON.stringify({ path, line: i + 1, col: m.index + m[0].length - m[1]!.length + 1, text: line }) + "\n");
          });
        }
        return { stream: this.#download(link, hits.join(""), after) };
      }
      case "files.create": {
        const files = this.#folder(p);
        if (files.has(p.path) || files.has(p.path + "/")) throw new HostError("invalid", "That name exists");
        files.set(p.kind === "dir" ? p.path + "/" : p.path, { text: p.content ?? "", version: 1 });
        return {};
      }
      case "files.copy": {
        const files = this.#project(p.projectId);
        const under = [...files.keys()].filter((k) => k === p.path || k.startsWith(p.path + "/"));
        if (under.length === 0) throw new HostError("not_found", `${p.path} is gone`);
        if (files.has(p.to) || files.has(p.to + "/")) throw new HostError("conflict", "something with that name already exists");
        for (const k of under) files.set(p.to + k.slice(p.path.length), { ...files.get(k)!, version: 1 });
        return {};
      }
      case "files.compareFolders": {
        const files = this.#project(p.projectId);
        const under = (dir: string) =>
          new Map([...files].filter(([k]) => !k.endsWith("/") && (dir === "" || k.startsWith(dir + "/"))).map(([k, f]) => [dir === "" ? k : k.slice(dir.length + 1), f.text]));
        const [left, right] = [under(p.path), under(p.to)];
        const entries: FolderEntry[] = [];
        for (const [k, text] of left) {
          if (!right.has(k)) entries.push({ path: k, state: "removed" });
          else if (right.get(k) !== text) entries.push({ path: k, state: "changed" });
        }
        for (const k of right.keys()) if (!left.has(k)) entries.push({ path: k, state: "added" });
        return { entries: entries.sort((a, b) => (a.path < b.path ? -1 : 1)) };
      }
      case "lsp.willMove": {
        if (this.moveEdits instanceof Error) throw this.moveEdits;
        return this.moveEdits ?? { title: "", files: [] };
      }
      case "lsp.moved":
        return {};
      case "files.rename":
      case "files.delete": {
        const files = this.#folder(p);
        const under = [...files.keys()].filter((k) => k === p.path || k.startsWith(p.path + "/"));
        if (under.length === 0) throw new HostError("not_found", `${p.path} is gone`);
        if (method === "files.rename" && (files.has(p.to) || files.has(p.to + "/"))) throw new HostError("invalid", "That name exists");
        for (const k of under) {
          if (method === "files.rename") files.set(p.to + k.slice(p.path.length), files.get(k)!);
          // As the host does, local history keeps what a delete takes.
          else if (!k.endsWith("/") && !p.checkout) this.keep(p.projectId, k, files.get(k)!.text);
          files.delete(k);
        }
        return {};
      }
      case "term.open": {
        const t = this.#terminal("shell", p.cols, p.rows);
        this.#shells.set(t.id, p.projectId);
        return t;
      }
      case "runs.list":
        this.#project(p.projectId);
        // As the host does, a watching device is not shown the commands or the variables.
        if (this.role !== "owner") return { runs: (this.runs.get(p.projectId) ?? []).map(({ env: _, ...r }) => ({ ...r, command: "" })) };
        return { runs: this.runs.get(p.projectId) ?? [], ...(this.runsUnreadable ? { unreadable: this.runsUnreadable } : {}) };
      case "runs.told":
        this.runsUnreadable = undefined;
        return {};
      case "runs.save": {
        const list = [...(this.runs.get(p.projectId) ?? [])];
        const run: RunConfig = { ...p.run, id: p.run.id || "r" + this.#nextId++ };
        const i = list.findIndex((r) => r.id === run.id);
        if (i >= 0) list[i] = run;
        else list.push(run);
        this.runs.set(p.projectId, list);
        after.push(() => this.emit("runs.changed", { projectId: p.projectId }));
        return run;
      }
      case "runs.delete":
        this.runs.set(p.projectId, (this.runs.get(p.projectId) ?? []).filter((r) => r.id !== p.id));
        after.push(() => this.emit("runs.changed", { projectId: p.projectId }));
        return {};
      case "runs.start": {
        const run = this.runs.get(p.projectId)?.find((r) => r.id === p.id);
        if (!run) throw new HostError("not_found", "that run configuration is gone");
        if (run.command !== p.command) throw new HostError("conflict", `${run.name} has changed since it was shown; check the command and run it again`);
        if (p.replace) this.terminals.delete(p.replace);
        const t = this.#terminal(run.name, p.cols, p.rows, `$ ${run.command}\r\n`);
        this.#shells.set(t.id, p.projectId);
        return t;
      }
      case "term.list":
        return { terminals: [...this.terminals.values()].filter((t) => this.#shells.get(t.id) === p.projectId) };
      case "term.attach": {
        const t = terminal();
        const stream = this.#nextStream++;
        this.#streams.set(stream, { link, term: t.id });
        after.push(() => this.#send(link, stream, utf8(t.output)));
        return { stream, terminal: t, replay: utf8(t.output).length };
      }
      case "term.input":
        terminal().input += p.data;
        after.push(() => this.output(p.id, p.data === "\r" ? "\r\n$ " : p.data));
        return {};
      case "term.resize": {
        const t = terminal();
        if (t.cols === p.cols && t.rows === p.rows && t.sizedBy === p.by) return {};
        Object.assign(t, { cols: p.cols, rows: p.rows, sizedBy: p.by });
        after.push(() => this.emit("term.resized", { id: t.id, cols: t.cols, rows: t.rows, by: p.by }));
        return {};
      }
      case "term.rename": {
        const t = terminal();
        const title = p.title.trim();
        if (!title || title.length > 60 || /[\x00-\x1f]/.test(title)) throw new HostError("invalid", "a name is one line of at most 60 characters");
        t.title = title;
        const { output: _o, input: _i, ...info } = t;
        after.push(() => this.emit("term.renamed", info));
        return info;
      }
      case "term.close":
        this.#closeTerminal(terminal().id);
        return {};
      case "devices.audit":
        return { entries: this.audit.filter((e) => !p.action || e.action === p.action) };
      case "devices.startPairing":
        return { url: "https://app.example/pair#1.r.s.f", expiresAt: new Date(Date.now() + this.pairingFor).toISOString(), qr: this.qrOf("https://app.example/pair#1.r.s.f") };
      case "devices.list":
        return { devices: this.devices, self: this.devices[0]?.id ?? "shell", notices: this.deviceNotices, emailPairing: this.emailPairing };
      case "devices.confirm": {
        // As the host's trust.Store.Confirm: only at the computer, with the
        // fingerprint listed beside the code compared.
        const d = this.devices.find((x) => x.id === p.id && !x.pending);
        if (!d) throw new HostError("not_found", "no such device");
        if (!this.local) throw new HostError("forbidden", "a device paired by email is confirmed at the machine, after comparing its safety code");
        if (p.fingerprint !== d.fingerprint) throw new HostError("forbidden", "compare the device's safety code, then make it an Owner");
        delete d.needsCode;
        this.emit("device.changed", d);
        return {};
      }
      case "devices.verify": {
        const d = this.devices.find((x) => x.pending && x.fingerprint === p.fingerprint);
        if (!d) throw new HostError("not_found", "no device waits with that code");
        if (p.yes) delete d.pending;
        else this.devices = this.devices.filter((x) => x !== d);
        after.push(() => this.emit("device.changed", { ...d }));
        return {};
      }
      case "devices.setRole": {
        // As the host's trust.Store.SetRole: a device paired by email whose code
        // nobody compared is made an Owner only at the computer, with the
        // fingerprint listed beside the code compared.
        const d = this.devices.find((x) => x.id === p.id && !x.pending);
        if (!d) throw new HostError("not_found", "no such device");
        if (p.role === "owner" && d.needsCode) {
          if (!this.local) throw new HostError("forbidden", "a device paired by email is made an Owner at the machine, after comparing its safety code");
          if (p.fingerprint !== d.fingerprint) throw new HostError("forbidden", "compare the device's safety code, then make it an Owner");
          delete d.needsCode;
        }
        d.role = p.role;
        this.emit("device.changed", d);
        return {};
      }
      case "devices.setEmailPairing":
        if (p.on && !this.local) throw new HostError("forbidden", "pairing by email can be turned on only at the machine itself");
        this.emailPairing = p.on;
        return {};
      case "push.status":
        return this.push;
      case "push.showing":
        this.showing = p.sessions;
        return {};
      case "push.subscribe": {
        const self = this.push.self;
        this.push = { ...this.push, devices: [...this.push.devices.filter((d) => d.id !== self), { id: self, name: "this device", kinds: p.kinds }] };
        return {};
      }
      case "push.unsubscribe":
        this.push = { ...this.push, devices: this.push.devices.filter((d) => d.id !== this.push.self) };
        return {};
      case "remote.get":
        return this.#remoteState();
      case "remote.set":
        this.remote = { ...this.remote, enabled: p.enabled, connected: p.enabled, relay: p.relay || this.remote.relay };
        return this.#remoteState();
      case "files.reveal":
      case "remote.retry":
        return {};
      case "remote.billingLink":
        return { ...(p.open ? {} : { url: "https://billing.example/start?t=fake" }), opened: p.open, expiresAt: new Date(Date.now() + 600_000).toISOString() };
      case "remote.desktops":
        return { desktops: this.desktops };
      case "remote.removeDesktop": {
        const d = this.desktops.find((x) => x.id === p.id);
        if (!d) throw new HostError("not_found", "That desktop is not on the account any more.");
        this.desktops = this.desktops.filter((x) => x !== d);
        if (d.self) this.remote = { ...this.remote, enabled: false, connected: false, account: undefined };
        else this.remote = { ...this.remote, account: { ...this.remote.account!, desktops: this.desktops.length } };
        return { left: d.self };
      }
      case "remote.deleteAccount":
        if (p.confirm !== "delete") throw new HostError("invalid", "Type delete to confirm.");
        if (this.remote.account?.subscribed) throw new HostError("conflict", "This account has a subscription, and deleting the account does not cancel it.");
        this.remote = { ...this.remote, enabled: false, connected: false, account: undefined };
        return { desktops: this.desktops.splice(0).length };
      case "remote.joinCode":
        return { code: "ABCD-EFGH", expiresAt: new Date(Date.now() + 3_600_000).toISOString(), qr: this.qrOf("ABCD-EFGH") };
      case "host.updateStatus":
      case "host.checkUpdate":
      case "host.restart":
      case "host.install":
        return { current: "ide-v0.10.2", versions: ["ide-v0.11.0", "ide-v0.10.2"], latest: "ide-v0.11.0", available: true, phase: "idle", working: 1, open: 3, local: true };
      case "host.autostart":
        return { on: this.autostart, local: this.local };
      case "host.setAutostart":
        if (p.on && !this.local) throw this.#atMachine();
        this.autostart = p.on;
        return { on: this.autostart, local: this.local };
      case "host.status":
        return { version: "fake", os: "linux", arch: "amd64" };
      case "state.notices":
        return { notices: this.stateNotices };
      case "state.dismiss":
        if (!this.stateNotices.some((n) => n.path === p.path)) throw new HostError("not_found", "that file is not there any more");
        this.stateNotices = this.stateNotices.filter((n) => n.path !== p.path);
        return {};
      case "state.reveal":
        if (!this.local) throw new HostError("forbidden", "folders can only be opened from the machine itself");
        return {};
      case "app.whatsNew":
        return { version: this.version, notes: this.releaseNotes };
      case "host.doctor":
        return { version: "fake", os: "linux", arch: "amd64", checks: this.doctor };
      case "host.logs":
        return { lines: this.log };
      case "history.list":
        return { entries: (this.history.get(p.projectId) ?? []).filter((v) => v.entry.path === p.path).map((v) => v.entry).reverse() };
      case "history.folder": {
        const files = new Map<string, HistoryFile>();
        for (const v of [...(this.history.get(p.projectId) ?? [])].reverse()) {
          if (p.path && !v.entry.path.startsWith(p.path + "/")) continue;
          const f = files.get(v.entry.path) ?? { latest: v.entry, count: 0, exists: this.#project(p.projectId).has(v.entry.path) };
          f.count++;
          files.set(v.entry.path, f);
        }
        return { files: [...files.values()] };
      }
      case "history.read":
      case "history.restore": {
        const v = this.history.get(p.projectId)?.find((x) => x.entry.id === p.id && x.entry.path === p.path);
        if (!v) throw new HostError("not_found", "that version is no longer kept");
        if (method === "history.read") return { stream: this.#download(link, v.text, after), version: v.entry.id, size: v.entry.size };
        const now = this.#project(p.projectId).get(p.path);
        if (p.while) {
          const w = this.history.get(p.projectId)?.find((x) => x.entry.id === p.while && x.entry.path === p.path);
          if (!w) throw new HostError("not_found", "that version is no longer kept");
          if (now?.text !== w.text) throw new HostError("conflict", "the file changed since that version");
        }
        if (now) this.keep(p.projectId, p.path, now.text);
        this.keep(p.projectId, p.path, v.text, { kind: "you" }, new Date(), true);
        after.push(() => this.touch(p.projectId, p.path, v.text));
        return {};
      }
      case "templates.list":
        return { templates: this.templates };
      case "templates.set": {
        const list = p.templates as LiveTemplate[];
        if (list.some((t) => !/^[A-Za-z_]\w*$/.test(t.abbr))) throw new HostError("invalid", "an abbreviation is a letter or _, then letters, digits or _, at most 30");
        this.templates = list;
        after.push(() => this.emit("templates.changed", {}));
        return { templates: list };
      }
      case "settings.get":
        return this.settings;
      case "settings.set": {
        const now = (this.settings = { ...this.settings, ...p } as Settings);
        after.push(() => this.emit("settings.changed", now));
        return now;
      }
      case "requests.list":
        return { requests: this.requests };
      case "requests.answer": {
        const r = this.requests.find((x) => x.id === p.id);
        if (!r) throw new HostError("not_found", "that request is gone");
        if (r.outcome !== "open") throw new HostError("conflict", "that request was already answered");
        if (this.minor < 1 && p.typed) throw new HostError("invalid", "that is not one of the choices");
        r.outcome = p.decision === "deny" || p.decision === "dismiss" ? "deniedSent" : "sent";
        after.push(() => this.emit("request.changed", { ...r }));
        return { ...r };
      }
      case "claude.status":
        this.claudeAsked++;
        if (!this.claudeInstalled) return { installed: false };
        return {
          installed: true,
          version: "2.1.300",
          ...(this.claudeNeeds && { needs: this.claudeNeeds }),
          signedIn: this.signedIn,
          apiKey: this.apiKey || this.keys.some((k) => k.projectId === p.projectId && k.name === "ANTHROPIC_API_KEY"),
          provider: this.providers.find((x) => x.id === this.projects.find((q) => q.id === p.projectId)?.provider)?.name,
        };
      case "checks.get":
        return this.checks;
      case "checks.allow":
        if (p.hash !== this.checks.hash) throw new HostError("conflict", "the checks file changed since it was shown");
        this.checks = { ...this.checks, allowed: true };
        return {};
      case "checks.run":
        this.checks = {
          ...this.checks,
          runs: this.checks.checks.map((c) => ({ projectId: p.projectId, commit: this.checks.commit, name: c.name, command: c.command, exit: 0, startedAt: "", logFile: c.name })),
        };
        after.push(() => this.checks.runs.forEach((r) => this.emit("check.changed", r)));
        return {};
      case "checks.output":
        return { text: this.checkOutput, truncated: false };
      case "team.roles.list":
        return { roles: this.roles };
      case "team.roles.save": {
        if (this.roles.some((r) => r.id !== p.id && r.name === p.name)) throw new HostError("conflict", "a role with that name already exists");
        const saved = { ...p, id: p.id || "r" + this.#nextId++ };
        this.roles = p.id ? this.roles.map((r) => (r.id === p.id ? saved : r)) : [...this.roles, saved];
        return { roles: this.roles };
      }
      case "team.roles.delete":
        this.roles = this.roles.filter((r) => r.id !== p.id);
        return { roles: this.roles };
      case "team.results":
        return { results: this.results.get(p.id) ?? [] };
      case "team.tree": {
        if (this.minor >= 14) return this.team;
        const { perSession: _, onComputer: __, ...before14 } = this.team;
        return before14;
      }
      case "team.approveSpawn":
        this.team = { ...this.team, pending: this.team.pending.filter((a) => a.id !== p.id) };
        after.push(() => this.emit("team.changed", this.team));
        return {};
      case "projects.setRerunOnSave": {
        const x = this.projects.find((q) => q.id === p.projectId)!;
        if (p.on) x.rerunOnSave = true;
        else delete x.rerunOnSave;
        return { ...x };
      }
      case "projects.setFormatOnSave": {
        const x = this.projects.find((q) => q.id === p.projectId)!;
        if (p.on) x.formatOnSave = true;
        else delete x.formatOnSave;
        return { ...x };
      }
      case "projects.setPullMode": {
        const x = this.projects.find((q) => q.id === p.projectId)!;
        if (p.mode) x.pullMode = p.mode;
        else delete x.pullMode;
        return { ...x };
      }
      case "team.setSpawnAsk": {
        const x = this.projects.find((q) => q.id === p.projectId)!;
        x.spawnUnasked = !p.ask;
        return { ...x };
      }
      case "providers.list":
        return this.providerList();
      case "providers.set": {
        const v: Provider = { ...p.provider };
        if (v.kind === "mlxasm") v.model ||= "qwen4-35b-a3b";
        if (v.kind === "mlxasm" && !v.modelPath) throw new HostError("invalid", "give the path of the model's GGUF file");
        if (!v.name.trim() || !v.model) throw new HostError("invalid", "name the model the server runs");
        if (this.providers.some((x) => x.id !== v.id && x.name.toLowerCase() === v.name.toLowerCase())) throw new HostError("conflict", "a provider with that name already exists");
        if (!v.id) v.id = `pr${this.providers.length + 1}`;
        const before = this.providers.find((x) => x.id === v.id);
        if (p.token) this.providerTokens.set(v.id, p.token);
        else if (p.clearToken || (before && !sameServer(before, v))) this.providerTokens.delete(v.id);
        v.hasToken = this.providerTokens.has(v.id);
        this.providers = this.providers.some((x) => x.id === v.id) ? this.providers.map((x) => (x.id === v.id ? v : x)) : [...this.providers, v];
        after.push(() => this.emit("providers.changed", this.providerList()));
        return this.providerList();
      }
      case "providers.remove": {
        const named = this.providerNamedBy(p.id);
        const x = this.providers.find((q) => q.id === p.id);
        if (x && named.length) throw new HostError("conflict", `${x.name} is used by ${named.join(" and ")}. Choose another provider for ${named.length === 1 ? "it" : "them"} first.`);
        this.providers = this.providers.filter((q) => q.id !== p.id);
        after.push(() => this.emit("providers.changed", this.providerList()));
        return this.providerList();
      }
      case "providers.status":
        return this.providerStatus(p.id);
      case "providers.pull": {
        const x = this.providers.find((q) => q.id === p.id);
        if (!x) throw new HostError("not_found", "that provider is gone");
        if (x.kind !== "ollama") throw new HostError("invalid", `${x.name}'s models are downloaded on its own server`);
        if (this.providerStatus(p.id).state === "downloading") throw new HostError("conflict", `${x.model} is already being downloaded`);
        after.push(() => this.setProviderStatus({ id: p.id, state: "downloading", completed: 0, total: 0 }));
        return {};
      }
      case "providers.cancelPull": {
        const x = this.providers.find((q) => q.id === p.id);
        if (!x || this.providerStatus(p.id).state !== "downloading") throw new HostError("conflict", `${x?.model ?? "The model"} is not being downloaded`);
        after.push(() => this.setProviderStatus({ id: p.id, state: "refused", code: "model_missing", reason: `The download of ${x.model} was cancelled. What came down is kept, so downloading it again goes on from there.` }));
        return {};
      }
      case "providers.test":
        this.checkProvider(p.id);
        return {};
      case "providers.models":
        this.checkProvider(p.id);
        return { models: this.providerModels };
      case "settings.setProvider": {
        const x = this.projects.find((q) => q.id === p.projectId)!;
        if (p.provider && p.provider !== "anthropic") x.provider = p.provider;
        else delete x.provider;
        return { ...x };
      }
      case "settings.setModel": {
        const x = this.projects.find((q) => q.id === p.projectId)!;
        if (p.model) x.model = p.model;
        else delete x.model;
        return { ...x };
      }
      case "keys.list":
        return { keys: this.keys };
      case "keys.set":
        this.keys = [...this.keys.filter((k) => k.name !== p.name || k.projectId !== p.projectId), { name: p.name, projectId: p.projectId, masked: "••••••••" }];
        return { keys: this.keys };
      case "keys.remove":
        this.keys = this.keys.filter((k) => k.name !== p.name || k.projectId !== p.projectId);
        return { keys: this.keys };
      case "usage.get":
        return this.usage;
      case "usage.setStatusLine":
        this.usage = { statusLine: p.on, windows: [], sessions: [] };
        return this.usage;
      case "sessions.list":
        return { sessions: this.sessions };
      case "sessions.start": {
        if (this.lowMemory && !p.startAnyway) throw new HostError("low_memory", this.lowMemory);
        if (p.newBranch && this.branches.includes(p.newBranch)) throw new HostError("invalid", "a branch with this name already exists");
        // Before the branch is made, as the host refuses a provider that is not ready.
        const provider = p.provider || this.roles.find((r) => r.id === p.roleId)?.provider || this.projects.find((x) => x.id === p.projectId)?.provider || "anthropic";
        if (provider !== "anthropic") this.checkProvider(provider);
        if (p.newBranch) this.branches.push(p.newBranch);
        return this.addSession(p.projectId, p.name || p.prompt?.slice(0, 40) || "New session", {
          state: p.prompt ? "working" : "idle", model: p.model || this.providers.find((x) => x.id === provider)?.model, permissionMode: p.permissionMode, provider,
        });
      }
      case "sessions.resume": {
        if (this.lowMemory && !p.startAnyway) throw new HostError("low_memory", this.lowMemory);
        const c = this.earlier.find((x) => x.conversationId === p.conversationId);
        if (p.fork) return this.addSession(p.projectId, `Fork of ${c?.title ?? "a conversation"}`);
        return this.addSession(p.projectId, c?.title ?? "Resumed", { conversationId: p.conversationId });
      }
      case "sessions.preview":
        return {
          command: ["claude", p.model && `--model ${p.model}`, p.prompt && JSON.stringify(p.prompt)].filter(Boolean).join(" "),
          ...(this.previewNote ? { note: this.previewNote } : {}),
        };
      case "sessions.stats":
        return { stats: this.sessions.filter((s) => s.state !== "exited").map((s) => ({ id: s.id, processes: 3, memory: 412 << 20, cpuPercent: 14 })) };
      case "sessions.listEarlier":
        return { conversations: this.earlier };
      case "sessions.transcript": {
        const text = this.transcripts.get(p.conversationId);
        if (text === undefined) throw new HostError("not_found", "that conversation is not stored");
        return { stream: this.#download(link, text, after), size: utf8(text).length, name: `${p.conversationId}.md` };
      }
      case "sessions.turns": {
        const all = this.turns.get(p.conversationId);
        if (all === undefined) throw new HostError("not_found", "that conversation is not stored");
        const from = p.after ?? 0;
        const next = from + this.pageTurns;
        const c = this.earlier.find((x) => x.conversationId === p.conversationId);
        return { title: c?.title ?? "Conversation", updatedAt: c?.updatedAt ?? new Date().toISOString(), turns: all.slice(from, next), ...(next < all.length && { next }) };
      }
      case "sessions.search": {
        const q = String(p.query).trim().toLowerCase();
        if (q.length < 2) throw new HostError("invalid", "search for 2 to 200 characters on one line");
        const held = (id: string) => this.sessions.find((s) => s.conversationId === id)?.id;
        const known = [...this.earlier, ...this.sessions.map((s) => ({ conversationId: s.conversationId, title: s.name, updatedAt: s.stateSince }))];
        const matches = known.flatMap((c) => {
          const lines = (this.transcripts.get(c.conversationId) ?? "").split("\n").filter((l) => l.toLowerCase().includes(q));
          return lines.length ? [{ ...c, sessionId: held(c.conversationId), snippets: lines.slice(0, 3) }] : [];
        });
        return { matches };
      }
      case "sessions.rename":
        session().name = p.name;
        return session();
      case "sessions.queue":
        // As the host does, a queued prompt changed since the client saw it is not replaced.
        if (p.was !== undefined && p.was !== (session().queued ?? "")) {
          throw new HostError("conflict", `the prompt queued for ${session().name} was changed on another device meanwhile, so yours was not queued: look at it, then queue again`);
        }
        session().queued = p.text.trim() || undefined;
        return session();
      case "sessions.pin":
        session().pinned = p.pinned || undefined;
        return session();
      case "sessions.restart":
        Object.assign(session(), { state: "idle", exitCode: undefined });
        return session();
      case "sessions.moveTo": {
        const s = session();
        if (this.lowMemory && !p.startAnyway) throw new HostError("low_memory", this.lowMemory);
        const to = p.provider === "anthropic" ? { id: "anthropic", model: undefined as string | undefined } : this.providers.find((x) => x.id === p.provider);
        if (!to) throw new HostError("not_found", "that provider is gone; choose another");
        if (to.id !== "anthropic") this.checkProvider(to.id);
        // As the host does from minor 24: one in a turn moves once it ends.
        if (p.afterTurn && this.minor >= 24 && (s.state === "working" || s.state === "waiting")) s.movingTo = to.id;
        else this.#move(s, to);
        after.push(() => this.emit("session.changed", { ...s }));
        return { ...s };
      }
      case "limits.get":
        return this.limits;
      case "limits.clear":
        after.push(() => this.setLimits({ limited: false }));
        return { limited: false };
      case "sessions.end": {
        const s = session();
        this.sessions = this.sessions.filter((x) => x !== s);
        this.#closeTerminal(s.termId);
        after.push(() => this.emit("session.exited", { id: s.id, exitCode: 0, ended: true }));
        return {};
      }
      case "sessions.attachImage": {
        const path = "/tmp/images/" + p.name;
        return { stream: this.#upload(link, p.size, () => {}), path };
      }
      case "vcs.repos":
        if (this.repos) return { repos: this.repos };
        return { repos: this.notGit ? [] : [{ path: "", branch: this.branch }] };
      case "vcs.status":
        return status();
      case "vcs.diff":
        return { diff: this.diffs.get(p.path) ?? "", binary: false, truncated: false, version: "v1" };
      case "vcs.log": {
        const at = Number(p.cursor ?? 0);
        const list = (p.ref ? (this.branchCommits.get(p.ref) ?? []) : this.commits).filter((c) => !p.path || this.commitFiles.get(c.id)?.some((f) => f.path === p.path));
        const next = at + this.logPage < list.length ? String(at + this.logPage) : undefined;
        return { commits: list.slice(at, at + this.logPage), next };
      }
      case "vcs.show": {
        const c = this.commits.find((x) => x.id.startsWith(p.commit));
        if (!c) throw new HostError("not_found", "no commit called " + p.commit);
        return { ...c, body: this.bodies.get(c.id) ?? c.subject, files: this.commitFiles.get(c.id) ?? [] };
      }
      case "vcs.hunk":
        return {};
      case "vcs.blame":
        return this.blames.get(p.path) ?? { commits: [], ranges: [] };
      case "vcs.lineLog":
        this.lineLogAsked = { start: p.start, end: p.end };
        return this.lineLogs.get(p.path) ?? { commits: [] };
      case "vcs.fileAt": {
        const files = this.atRef.get(p.ref);
        if (!files) throw new HostError("not_found", `no commit called ${p.ref}`);
        const commit = /^[0-9a-f]{40}$/.test(p.ref) ? p.ref : "c".repeat(40);
        const f = files.get(p.path);
        if (!f) return { commit, path: p.path, missing: true, size: 0 };
        return { commit, path: f.from ?? p.path, stream: this.#download(link, f.text, after), size: utf8(f.text).length };
      }
      case "vcs.stage":
        return {};
      case "vcs.unstage":
        this.changes.set(
          p.projectId,
          (this.changes.get(p.projectId) ?? []).map((c) => (p.paths.includes(c.path) ? { ...c, index: ".", worktree: c.worktree === "." ? c.index : c.worktree } : c)),
        );
        return {};
      case "vcs.revert":
        this.changes.set(p.projectId, (this.changes.get(p.projectId) ?? []).filter((c) => !p.paths.includes(c.path)));
        return {};
      case "vcs.commit": {
        if (this.repos) {
          const { checkout } = inRepo();
          this.repoChanges.set(checkout, (this.repoChanges.get(checkout) ?? []).filter((c) => !p.paths.includes(c.path)));
          this.repoAhead.set(checkout, (this.repoAhead.get(checkout) ?? 0) + 1);
          return { commit: "c" + this.#nextId++ };
        }
        if (p.expectedHead && p.expectedHead !== this.head) throw new HostError("conflict", "The branch moved");
        this.changes.set(p.projectId, (this.changes.get(p.projectId) ?? []).filter((c) => !p.paths.includes(c.path)));
        this.head = "c" + this.#nextId++;
        this.headMessage = p.message;
        // A commit finishes the merge under way, as git's does.
        this.merging = undefined;
        // An amend replaces a commit: one that was pushed is now one ahead and one behind.
        if (p.amend && this.ahead === 0) this.behind++;
        if (!p.amend || this.ahead === 0) this.ahead++;
        return { commit: this.head };
      }
      case "vcs.unlock":
        this.staleLock = false;
        return {};
      case "vcs.init":
        if (!this.notGit) throw new HostError("conflict", "this folder is already in a git repository");
        this.notGit = false;
        // A new repository has nothing committed.
        this.head = "";
        return {};
      case "vcs.lastCommit":
        return {
          id: this.head,
          parents: this.headParents,
          author: "Ada",
          email: "ada@example.com",
          date: "2026-03-01T10:00:00Z",
          subject: this.headMessage.split("\n", 1)[0]!,
          message: this.headMessage,
          // In this fake, a commit is on the remote until a commit is made after a push.
          pushed: this.ahead === 0 ? ["origin/" + this.branch] : [],
        };
      case "vcs.fetch":
      case "vcs.pull": {
        // As the host does: no mode named is the project's kept one.
        const mode = method === "vcs.pull" ? (p.mode ?? this.projects.find((q) => q.id === p.projectId)?.pullMode) : undefined;
        if (method === "vcs.pull" && this.pullError) throw new HostError("git", "git pull failed", this.pullError);
        if (method === "vcs.pull" && this.diverged && !mode) throw new HostError("conflict", "this branch and origin/main have both moved on", "diverged");
        if (method === "vcs.pull" && mode && this.stopOn.length > 0) {
          if (mode === "rebase") this.operation = "rebase";
          else this.merging = "Merge branch 'main' of origin";
          return { output: "", conflicts: this.#stop(p.projectId) };
        }
        if (method === "vcs.pull") this.behind = 0;
        return { output: "Already up to date." };
      }
      case "vcs.pushPlan":
        return this.pushPlan;
      case "vcs.push":
        if (this.repos) {
          const { checkout } = inRepo();
          this.repoAhead.delete(checkout);
          if (!p.noUpstream) this.repoNewBranch.delete(checkout);
          return { output: "" };
        }
        if (this.pushRisk && p.confirm !== this.pushRisk) throw new HostError("conflict", "this push needs confirmation: " + this.pushRisk, this.pushRisk);
        if (this.pushError) throw new HostError("git", "git push failed", this.pushError);
        this.ahead = 0;
        return { output: "" };
      case "vcs.mergePreview": {
        const merge = this.#underWay(this.merges[p.checkout] ?? this.merge);
        if (p.summary) return { ...merge, diff: "", diffFiles: [], uncommitted: "", uncommittedFiles: [] };
        // A test that gives only the diff text has its files listed from it, as the host lists them.
        return {
          ...merge,
          diffFiles: merge.diffFiles.length ? merge.diffFiles : listed(merge.diff),
          uncommittedFiles: merge.uncommittedFiles.length ? merge.uncommittedFiles : listed(merge.uncommitted),
        };
      }
      case "vcs.undoHunk":
        return {};
      case "review.comments":
      case "review.addComment":
      case "review.editComment":
      case "review.markSent":
      case "review.resolveComments":
      case "review.deleteComments": {
        const checkout = p.checkout ?? "";
        if (method === "review.addComment") {
          const { projectId: _, checkout: __, ...c } = p;
          this.comments.push({ ...c, id: "rc" + this.#nextId++, checkout });
        } else if (method === "review.editComment") {
          const c = this.comments.find((x) => x.id === p.id && x.checkout === checkout);
          if (!c) throw new HostError("not_found", "that comment was deleted");
          if (c.sentAt) throw new HostError("conflict", "that comment was sent, so it is no longer a draft");
          c.body = p.body;
        } else if (method === "review.markSent") {
          for (const c of this.comments) if (c.checkout === checkout && p.ids.includes(c.id) && !c.sentAt) Object.assign(c, { sentTo: p.to, sentAt: new Date().toISOString() });
        } else if (method === "review.resolveComments") {
          for (const c of this.comments) if (c.checkout === checkout && p.ids.includes(c.id) && c.sentAt) c.resolved = p.resolved;
        } else if (method === "review.deleteComments") {
          this.comments = this.comments.filter((x) => x.checkout !== checkout || !p.ids.includes(x.id));
        }
        if (method !== "review.comments") after.push(() => this.emit("review.changed", { projectId: p.projectId, checkout }));
        return { comments: this.comments.filter((x) => x.checkout === checkout).map(({ checkout: _, ...c }) => c) };
      }
      case "vcs.merge": {
        const merge = this.#underWay(this.merges[p.checkout] ?? this.merge);
        if (p.commit !== merge.commit || p.intoCommit !== merge.intoCommit) throw new HostError("conflict", "a branch moved since you were asked; look again");
        if (merge.blocked) throw new HostError("conflict", merge.blocked);
        if (this.stopOn.length > 0) {
          this.merging = "Merge branch '" + merge.branch + "'";
          return { conflicts: this.#stop(p.projectId) };
        }
        if (p.fastForward && !merge.fastForward) throw new HostError("conflict", `${merge.into} has moved on since the branch started`);
        return { commit: p.fastForward ? merge.commit : "9b01e44" };
      }
      case "vcs.abort":
        this.merging = undefined;
        this.operation = undefined;
        return {};
      case "vcs.continue":
      case "vcs.skip":
        this.operation = undefined;
        this.progress = undefined;
        return {};
      case "vcs.refs":
        return {
          current: this.branch,
          local: this.branches.map((name) => ({ name, merged: !this.unmerged.has(name) })),
          remote: this.remoteBranches,
          tags: this.tags,
        };
      case "vcs.switch": {
        const name = p.remote ? p.branch.slice(p.branch.indexOf("/") + 1) : p.branch;
        if (!p.remote && !this.branches.includes(name)) throw new HostError("not_found", "there is no branch " + name);
        if (!this.branches.includes(name)) this.branches.push(name);
        this.branch = name;
        return {};
      }
      case "vcs.branchCreate":
        if (this.branches.includes(p.name)) throw new HostError("invalid", "a branch with this name already exists");
        this.branches.push(p.name);
        if (p.switch) this.branch = p.name;
        return {};
      case "vcs.branchRename":
        this.branches = this.branches.map((b) => (b === p.name ? p.to : b));
        if (this.branch === p.name) this.branch = p.to;
        return {};
      case "vcs.tagCreate":
        if (this.tags.some((t) => t.name === p.name)) throw new HostError("invalid", "a tag with this name already exists");
        this.tags = [{ name: p.name, commit: p.commit, ...(p.message ? { annotated: true, subject: p.message.split("\n")[0] } : {}) }, ...this.tags];
        return {};
      case "vcs.tagPush":
        return { output: "" };
      case "vcs.tagDelete": {
        const tag = this.tags.find((t) => t.name === p.name);
        if (!tag) throw new HostError("not_found", "there is no tag " + p.name);
        this.tags = this.tags.filter((t) => t !== tag);
        // An annotated tag holds its own object; a plain one its commit.
        const object = tag.annotated ? "7a90" + tag.commit.slice(4) : tag.commit;
        this.#deletedTags.set(p.name + " " + object, tag);
        return { output: "", ...(this.minor >= 19 && { object }) };
      }
      case "vcs.tagRestore": {
        if (this.tags.some((t) => t.name === p.name)) throw new HostError("conflict", "there is a tag " + p.name + " already");
        const tag = this.#deletedTags.get(p.name + " " + p.object);
        if (!tag) throw new HostError("not_found", "git no longer has what the tag named");
        this.tags = [tag, ...this.tags];
        return {};
      }
      case "vcs.branchDelete":
        if (this.unmerged.has(p.name) && !p.force) throw new HostError("conflict", p.name + " has commits that are not merged");
        this.branches = this.branches.filter((b) => b !== p.name);
        return { commit: "abc1234" + "0".repeat(33), short: "abc1234" };
      case "vcs.compareBranches":
        return this.compared;
      case "vcs.resetPreview":
        return this.resetPreview;
      case "vcs.reset":
        this.resetTo = { commit: p.commit, mode: p.mode };
        return {};
      case "vcs.rebase":
        if (this.pushedCommits > 0 && !p.rewrite) throw new HostError("conflict", `${this.pushedCommits} of these commits are on origin/main already`, "rewrite");
      // falls through
      case "vcs.cherryPick":
      case "vcs.revertCommit":
      case "vcs.integrate":
      case "vcs.unstash": {
        if (method === "vcs.unstash" && !p.keep) this.stashList = this.stashList.filter((s) => s.id !== p.id);
        if (this.stopOn.length === 0) return {};
        this.operation = method === "vcs.cherryPick" ? "cherry-pick" : method === "vcs.revertCommit" ? "revert" : (method === "vcs.integrate" && p.rebase) || method === "vcs.rebase" ? "rebase" : undefined;
        if (method === "vcs.integrate" && !p.rebase) this.merging = "Merge branch '" + p.branch + "'";
        return { conflicts: this.#stop(p.projectId) };
      }
      case "vcs.patch":
        return { diff: "diff --git a/" + p.paths.join(" ") + "\n", binary: false, truncated: false };
      case "vcs.applyPatch":
        return { files: ["a.txt"] };
      case "vcs.bisect":
        return this.bisect;
      case "vcs.bisectStart":
        this.operation = "bisect";
        this.bisect = { active: true, current: "d".repeat(40), bad: this.head, good: [p.good], skipped: [], remaining: 4 };
        return this.bisect;
      case "vcs.bisectMark":
        this.bisect = { ...this.bisect, remaining: Math.max(0, this.bisect.remaining - 2) };
        if (this.bisect.remaining === 0) this.bisect.firstBad = this.bisect.current;
        return this.bisect;
      case "vcs.branchSummary":
        return this.summary;
      case "vcs.worktreeDiff":
        if (p.from) return { commit: p.ref, from: p.from, files: this.commitsFiles };
        return { commit: "c".repeat(40), files: this.worktreeFiles };
      case "vcs.stashes":
        return { stashes: this.stashList };
      case "vcs.stash":
        this.stashList.unshift({ id: "s" + this.#nextId++, message: "On " + this.branch + ": " + (p.message || "WIP"), date: "2026-03-01T10:00:00Z" });
        this.changes.set(p.projectId, p.paths ? (this.changes.get(p.projectId) ?? []).filter((c) => !p.paths!.includes(c.path)) : []);
        return {};
      case "vcs.stashBranch":
        this.stashList = this.stashList.filter((s) => s.id !== p.id);
        this.branch = p.name;
        return {};
      case "vcs.stashDrop": {
        const s = this.stashList.find((x) => x.id === p.id);
        if (!s) throw new HostError("not_found", "that stash is not there any more");
        this.stashList = this.stashList.filter((x) => x !== s);
        this.#dropped.set(s.id, s);
        this.emit("vcs.changed", { projectId: p.projectId, ...(p.checkout ? { checkout: p.checkout } : {}) });
        return this.minor >= 19 ? { commit: s.id, message: s.message } : {};
      }
      case "vcs.stashRestore": {
        const s = this.#dropped.get(p.commit);
        if (!s) throw new HostError("not_found", "git no longer has that stash");
        if (this.stashList.some((x) => x.id === s.id)) throw new HostError("conflict", "that stash is on the list already");
        this.stashList.unshift({ ...s, message: p.message });
        this.emit("vcs.changed", { projectId: p.projectId, ...(p.checkout ? { checkout: p.checkout } : {}) });
        return {};
      }
      case "vcs.shelves":
        return { shelves: this.shelfList.map(({ took: _, ...s }) => s) };
      case "vcs.shelve": {
        const all = this.changes.get(p.projectId) ?? [];
        const whole = p.paths ?? [];
        const files = [...new Set([...whole, ...(p.hunks ?? []).map((h: { path: string }) => h.path)])].sort();
        const shelf = { id: "sh" + this.#nextId++, name: p.name.trim(), date: "2026-12-11T10:00:00Z", files, took: all.filter((c) => whole.includes(c.path)) };
        this.shelfList.unshift(shelf);
        this.changes.set(p.projectId, all.filter((c) => !whole.includes(c.path)));
        this.emit("vcs.changed", { projectId: p.projectId, ...(p.checkout ? { checkout: p.checkout } : {}) });
        const { took: _, ...shown } = shelf;
        return this.minor >= 17 && this.shelveLeft.length > 0 ? { ...shown, left: this.shelveLeft } : shown;
      }
      case "vcs.unshelve": {
        const shelf = this.shelfList.find((s) => s.id === p.id);
        if (!shelf) throw new HostError("not_found", "that shelf is not there any more");
        if (this.unshelveFails.length > 0) return { files: shelf.files, failed: this.unshelveFails };
        this.shelfList = this.shelfList.filter((s) => s !== shelf);
        this.changes.set(p.projectId, [...(this.changes.get(p.projectId) ?? []), ...shelf.took]);
        this.emit("vcs.changed", { projectId: p.projectId, ...(p.checkout ? { checkout: p.checkout } : {}) });
        return { files: shelf.files };
      }
      case "vcs.shelfDiff": {
        const shelf = this.shelfList.find((s) => s.id === p.id);
        if (!shelf) throw new HostError("not_found", "that shelf is not there any more");
        const diff = shelf.files.map((f) => `diff --git a/${f} b/${f}\n--- a/${f}\n+++ b/${f}\n@@ -1 +1 @@\n-before\n+shelved\n`).join("");
        return { diff, binary: false, truncated: false, version: "v" };
      }
      case "vcs.shelfDrop":
        this.shelfList = this.shelfList.filter((s) => s.id !== p.id);
        this.emit("vcs.changed", { projectId: p.projectId, ...(p.checkout ? { checkout: p.checkout } : {}) });
        return {};
      case "vcs.conflicts":
        return {
          files: (this.changes.get(p.projectId) ?? []).filter((c) => c.conflict).map((c) => ({ path: c.path, ours: true, theirs: true, ...(this.submodules.has(c.path) ? { submodule: true } : {}) })),
        };
      case "vcs.resolve":
        this.changes.set(p.projectId, (this.changes.get(p.projectId) ?? []).map((c) => (c.path === p.path ? { ...c, conflict: false, index: "M", worktree: "." } : c)));
        return {};
      case "vcs.branches":
        if (this.notGit) throw new HostError("git", "fatal: not a git repository");
        return { current: this.branch, branches: this.branches };
      case "vcs.worktrees.list":
        if (this.repos) {
          const worktrees = this.worktrees.filter((w) => (w.repo ?? "") === (p.repo ?? ""));
          const paths = new Set(worktrees.map((w) => w.path));
          return { worktrees, overlaps: this.overlaps.filter((o) => paths.has(o.a)), order: this.order.filter((o) => paths.has(o.path)) };
        }
        return { worktrees: this.worktrees, overlaps: this.overlaps, order: this.order };
      case "vcs.worktrees.create": {
        const w = { path: `/work/${p.branch}`, branch: p.branch, merged: true, ...(p.repo ? { repo: p.repo } : {}) };
        this.worktrees.push(w);
        return w;
      }
      case "vcs.worktrees.ignored":
        return this.ignored;
      case "vcs.worktrees.remove": {
        const gone = this.worktrees.find((w) => w.path === p.path);
        // Discarding throws away the work that would keep it, as the host does, but nothing else.
        if (p.discard && gone && !gone.made) throw new HostError("conflict", "this working tree was not made by Flockdeck, so its work is not discarded; remove it with git");
        const work = p.discard && (gone?.kept === "not merged" || gone?.kept === "uncommitted work");
        if (gone?.kept && !work) throw new HostError("conflict", "this working tree is kept: " + gone.kept);
        if (p.discard && this.sessions.some((s) => s.checkout === p.path && s.state !== "exited")) throw new HostError("conflict", "this working tree is kept: a session is running in it");
        this.worktrees = this.worktrees.filter((w) => w.path !== p.path);
        if ((p.deleteBranch || p.discard) && gone) this.branches = this.branches.filter((b) => b !== gone.branch);
        return {};
      }
      case "vcs.worktrees.prune": {
        const before = this.worktrees.length;
        this.worktrees = this.worktrees.filter((w) => !w.prunable);
        return { pruned: before - this.worktrees.length };
      }
      default:
        throw new HostError("unavailable", `${method} is not in the fake host`);
    }
  }
}
