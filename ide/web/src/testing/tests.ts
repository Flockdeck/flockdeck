// The test runner, for the open project: its latest run's packages, tests
// and subtests, the output of the one chosen, and running them again. The
// host runs go test and keeps the run; a Watch window has only the counts.
import type { Coverage, CoverSpan, FileCoverage, Project, RunConfig, TestHistoryEntry, TestNode, TestOutput, TestPick, TestRef, TestSummary, TestTree } from "../../../proto/ts/proto.ts";
import { createStore, type Store } from "../app/store.ts";
import type { Transport } from "../net/transport.ts";

export interface TestsView {
  /** The latest run's state and counts, as every window gets them. */
  summary: TestSummary | undefined;
  /** The latest run in full, for an Owner. */
  tree: TestTree | undefined;
  /** The node chosen, and its output. */
  chosen: number | undefined;
  output: TestOutput | undefined;
  /** Whether tests that passed are listed. */
  passedShown: boolean;
  /** The latest coverage run's coverage, which later runs without it keep. */
  coverage: { run: string; checkout: string; data: Coverage } | undefined;
  /** Whether the editor marks the lines coverage found. */
  coverageShown: boolean;
  /** Whether the view shows the project's earlier runs, and those runs, newest first, once read. */
  historyShown: boolean;
  history: TestHistoryEntry[] | undefined;
  /** The earlier runs could not be read. */
  historyFailed: boolean;
  /** Whether saving a file of the project runs the latest run again. */
}

/** The node chosen to show the coverage of the run, not a test's output. */
export const coverageNode = -1;

/** How long after a save Rerun on save waits for more saves, in milliseconds. */
export const rerunDelay = 400;

/** What the test runner needs from the window. */
export interface TestsWindow {
  readonly transport: Pick<Transport, "call">;
  /** The open project and checkout. */
  here(): { projectId: string; checkout: string };
  /** The project's run configurations. */
  runs(): readonly RunConfig[];
  watchOnly(): boolean;
  readOnly(): boolean;
  attempt(action: () => Promise<unknown>): Promise<boolean>;
  say(text: string): void;
  /** Shows the dock's Tests view. */
  showTests(): void;
  /** Whether the open project runs its latest tests again on each save, as the host keeps it. */
  rerunOnSave(): boolean;
  /** Keeps a project the host sent back after a change. */
  replaceProject(p: Project): void;
}

const empty = (): TestsView => ({ summary: undefined, tree: undefined, chosen: undefined, output: undefined, passedShown: true, coverage: undefined, coverageShown: true, historyShown: false, history: undefined, historyFailed: false });

export class Tests {
  readonly store: Store<TestsView> = createStore(empty());
  #w: TestsWindow;
  #project = "";
  // A read of the run is under way, and another change came in meanwhile.
  #reading = false;
  #again = false;

  constructor(w: TestsWindow) {
    this.#w = w;
  }

  /** Reads the project's latest run. */
  async load(projectId: string): Promise<void> {
    this.#project = projectId;
    clearTimeout(this.#saveTimer);
    this.store.set(empty());
    if (!projectId || this.#w.watchOnly()) return;
    await this.#w.attempt(() => this.#read());
  }

  /** A run of some project changed. */
  async changed(s: TestSummary): Promise<void> {
    if (s.projectId !== this.#project) return;
    const was = this.store.get().summary;
    if (was?.run !== s.run) this.store.set({ chosen: undefined, output: undefined });
    this.store.set({ summary: s });
    if (this.#w.watchOnly()) return;
    if (s.state !== "running" && this.store.get().historyShown) void this.#history();
    if (this.#reading) return void (this.#again = true);
    this.#reading = true;
    try {
      do {
        this.#again = false;
        await this.#read();
      } while (this.#again);
    } finally {
      this.#reading = false;
    }
  }

  async #read(): Promise<void> {
    const projectId = this.#project;
    const tree = await this.#w.transport.call("tests.status", { projectId });
    if (this.#project !== projectId) return;
    this.store.set({ tree, summary: tree.summary.run ? tree.summary : undefined });
    const run = tree.summary.run;
    if (tree.coverage && tree.summary.state !== "running" && this.store.get().coverage?.run !== run) {
      await this.#w.attempt(async () => {
        const data = await this.#w.transport.call("tests.coverage", { projectId, run });
        if (this.#project === projectId) this.store.set({ coverage: { run, checkout: tree.summary.checkout ?? "", data }, coverageShown: true });
      });
    }
    const chosen = this.store.get().chosen;
    if (chosen !== undefined && chosen !== coverageNode) await this.#readOutput(chosen);
  }

  /**
   * Runs a test run configuration as shown, all of it or the tests picked, with
   * coverage if asked, in the window's checkout or the one given.
   */
  async start(run: RunConfig, only?: TestPick[], coverage = false, checkout = this.#w.here().checkout): Promise<void> {
    if (this.#w.readOnly()) return;
    const { projectId } = this.#w.here();
    await this.#w.attempt(async () => {
      await this.#w.transport.call("tests.start", { projectId, checkout, id: run.id, command: run.command, ...(only && { only }), ...(coverage && { coverage }) });
      this.#w.showTests();
    });
  }

  /** Runs one test, or subtest, of the package in a folder of the window's checkout or the one given. */
  async startOne(dir: string, test: string, checkout = this.#w.here().checkout): Promise<void> {
    if (this.#w.readOnly()) return;
    const { projectId } = this.#w.here();
    await this.#w.attempt(async () => {
      await this.#w.transport.call("tests.startOne", { projectId, checkout, dir, test });
      this.#w.showTests();
    });
  }

  /** Runs the latest run again, all of it or the tests picked. */
  async rerun(picks?: TestPick[]): Promise<void> {
    const tree = this.store.get().tree;
    if (!tree?.summary.run) return;
    if (!tree.config) {
      const test = picks?.length === 1 ? picks[0]!.test : picks ? undefined : tree.summary.title;
      return test && tree.dir !== undefined ? this.startOne(tree.dir, test) : this.#w.say("Pick one test to run it again.");
    }
    const run = this.#w.runs().find((r) => r.id === tree.config);
    if (!run) return this.#w.say("That run configuration is gone.");
    await this.start(run, picks, !!tree.coverage);
  }

  /** Turns running the latest run again on each save on or off. */
  async setRerunOnSave(on: boolean): Promise<void> {
    const projectId = this.#project;
    const done = await this.#w.attempt(async () => this.#w.replaceProject(await this.#w.transport.call("projects.setRerunOnSave", { projectId, on })));
    if (done && on) this.#w.say("Saving a file runs the tests again.");
  }

  #saveTimer: ReturnType<typeof setTimeout> | undefined;

  /**
   * A file of a project was saved: with Rerun on save, the latest run, once
   * ended, runs again. Saves close together run it once.
   */
  saved(projectId: string): void {
    const { tree, summary } = this.store.get();
    if (!this.#w.rerunOnSave() || projectId !== this.#project || !tree?.summary.run || this.#w.readOnly()) return;
    if (summary?.state === "running") return;
    clearTimeout(this.#saveTimer);
    this.#saveTimer = setTimeout(() => {
      if (this.store.get().summary?.state !== "running") void this.rerun();
    }, rerunDelay);
  }

  /** Shows or hides the project's earlier runs, reading them when shown. */
  async showHistory(on: boolean): Promise<void> {
    this.store.set({ historyShown: on });
    if (on && !this.#w.watchOnly()) await this.#history();
  }

  async #history(): Promise<void> {
    this.store.set({ historyFailed: false });
    if (!(await this.#w.attempt(() => this.#readHistory()))) this.store.set({ historyFailed: true });
  }

  async #readHistory(): Promise<void> {
    const projectId = this.#project;
    const { runs } = await this.#w.transport.call("tests.history", { projectId });
    if (this.#project === projectId) this.store.set({ history: runs });
  }

  /** Runs again the tests that failed in the latest run. */
  async rerunFailed(): Promise<void> {
    const picks = failedPicks(this.store.get().tree?.nodes ?? []);
    if (!picks.length) return this.#w.say("No test failed.");
    await this.rerun(picks);
  }

  async stop(): Promise<void> {
    const s = this.store.get().summary;
    if (s?.state !== "running") return;
    await this.#w.attempt(() => this.#w.transport.call("tests.stop", { projectId: this.#project, run: s.run }));
  }

  /** Shows a node's output: 0 is what the tests wrote outside the packages, coverageNode the run's coverage. */
  async choose(node: number): Promise<void> {
    this.store.set({ chosen: node, output: undefined });
    if (node === coverageNode) return;
    await this.#w.attempt(() => this.#readOutput(node));
  }

  async #readOutput(node: number): Promise<void> {
    const tree = this.store.get().tree;
    if (!tree?.summary.run) return;
    const output = await this.#w.transport.call("tests.output", { projectId: this.#project, run: tree.summary.run, node });
    if (this.store.get().chosen === node && this.store.get().tree?.summary.run === tree.summary.run) this.store.set({ output });
  }

  showPassed(on: boolean): void {
    this.store.set({ passedShown: on });
  }

  /** Shows or hides the editor's coverage marks. */
  showCoverage(on: boolean): void {
    this.store.set({ coverageShown: on });
  }


}

/** A node as a rerun names it: its package, and its test if it is one. */
export const pickOf = (n: TestNode): TestPick => (n.test ? { package: n.package, test: n.test } : { package: n.package });

/**
 * The failed tests to run again: each failed test none of whose subtests
 * failed, so a table test reruns only its failed rows, and each failed
 * package with no failed test, as one that did not build.
 */
export function failedPicks(nodes: readonly TestNode[]): TestPick[] {
  const failedChild = new Set(nodes.filter((n) => n.state === "fail" && n.parent).map((n) => n.parent));
  return nodes.filter((n) => n.state === "fail" && !failedChild.has(n.id)).map(pickOf);
}

/** How a node is named in the tree: a package by its path, a test by its own name. */
export const nodeName = (n: TestNode): string => n.name || n.package;

/** What ran a run's tests, as the counts name it. */
const kindNames: Record<string, string> = { go: "go test", node: "node --test", vitest: "vitest", pytest: "pytest" };

/** An elapsed time, as the tree shows it. */
export const elapsedText = (ms: number): string => (ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(ms < 10000 ? 2 : 1)} s`);

/** What the counts say: "3 passed, 1 failed". */
export function countsText(s: TestSummary | undefined): string {
  if (!s) return "No tests have run. Run a go test, node --test, vitest or pytest configuration from Run configurations, or a Go test from its func.";
  const c = s.counts;
  const parts = [c.passed && `${c.passed} passed`, c.failed && `${c.failed} failed`, c.skipped && `${c.skipped} skipped`, c.running && `${c.running} running`].filter(Boolean);
  const said = parts.length ? parts.join(", ") : "No tests";
  if (s.state === "running") return said;
  if (s.state === "stopped") return `Stopped. ${said}`;
  return s.exitCode && !c.failed ? `${said}. ${kindNames[s.kind ?? "go"] ?? "The tests"} ended with exit code ${s.exitCode}` : said;
}

/**
 * What a screen reader is told of a run: that it started, and its counts once
 * it ends. The counts shown change with every result, which would be read out
 * one by one.
 */
export function announcedText(s: TestSummary | undefined): string {
  if (!s) return "";
  if (s.state === "running") return "Tests running";
  return countsText(s);
}

/** A file and line named in a test's output, and where it is in the text. */
export interface Place {
  from: number;
  to: number;
  path: string;
  line: number;
}

/**
 * The files and lines a test's output names, as go test and the testing
 * package write them: a bare name is in the package's folder, a path with a
 * folder starts from where go test ran. Paths are relative to the checkout;
 * an absolute path, or one that leaves the checkout, is not linked.
 */
export function places(text: string, pkgDir: string | undefined, folder: string): Place[] {
  const out: Place[] = [];
  for (const m of text.matchAll(/(?<![\w./\\-])((?:\.{0,2}\/)?[\w.\-/]*\.go):(\d+)(?::\d+)?/g)) {
    const name = m[1]!;
    const from = name.includes("/") ? folder : pkgDir;
    if (from === undefined || name.startsWith("/")) continue;
    const path = joined(from, name);
    if (path === undefined) continue;
    out.push({ from: m.index!, to: m.index! + m[0].length, path, line: Number(m[2]) });
  }
  return out;
}

// A relative path joined to a folder of the checkout, or undefined if it leaves it.
function joined(dir: string, name: string): string | undefined {
  const parts: string[] = [];
  for (const p of [...dir.split("/"), ...name.split("/")]) {
    if (p === "" || p === ".") continue;
    if (p === "..") {
      if (!parts.length) return undefined;
      parts.pop();
    } else parts.push(p);
  }
  return parts.join("/");
}

// go test; node with --test; vitest, alone or through a package manager, but not its other commands.
/** A pytest command, as the host reads one: pytest, or python -m pytest. */
export const pytestCommand = /^\s*(?:pytest|(?:python3?|py)\s+-m\s+pytest)(?:\s|$)/;

const testCommand = /^\s*(?:go\s+test(?:\s|$)|pytest(?:\s|$)|(?:python3?|py)\s+-m\s+pytest(?:\s|$)|node\s(?:.*\s)?--test(?:\s|$)|(?:(?:npx|bunx|pnpm(?:\s+exec)?|yarn(?:\s+exec)?|npm\s+exec(?:\s+--)?)\s+)?vitest(?:\s|$)(?!\s*(?:bench|related|list|typecheck|init)\b))/;

/** The lines of a file the editor marks with coverage, if coverage of it is shown. */
export function spansIn(v: TestsView, checkout: string, path: string): readonly CoverSpan[] | undefined {
  if (!v.coverageShown || v.coverage?.checkout !== checkout) return undefined;
  return v.coverage.data.files.find((f) => f.path === path)?.spans;
}

/** Whether a run configuration can run with coverage. */
export function whyNoCoverage(run: Pick<RunConfig, "command">): string | undefined {
  return whyNoTests(run) || /^\s*node\s/.test(run.command) || pytestCommand.test(run.command) ? "Coverage runs for go test and vitest configurations." : undefined;
}

/** A share of statements, as the Tests view shows it: "75.0%". */
export const percentText = (covered: number, total: number): string => (total ? `${((covered / total) * 100).toFixed(1)}%` : "No statements");

/** The statements of all a coverage run's files together. */
export const coverageTotal = (files: readonly FileCoverage[]): { covered: number; total: number } =>
  files.reduce((t, f) => ({ covered: t.covered + f.covered, total: t.total + f.total }), { covered: 0, total: 0 });

/** What the Tests view's status says of the coverage of the run it shows, once it has ended. */
export function coverageSaid(summary: TestSummary | undefined, coverage: { run: string; data: Coverage } | undefined): string {
  if (!summary || !coverage || summary.state === "running" || coverage.run !== summary.run) return "";
  if (coverage.data.unread) return "No coverage.";
  const { covered, total } = coverageTotal(coverage.data.files);
  return `Coverage ${percentText(covered, total)} of statements.`;
}

/** A package of a run's coverage: its files and their statements together. */
export interface PackageCoverage {
  pkg: string;
  covered: number;
  total: number;
  files: FileCoverage[];
}

/** A run's coverage by package, in the order the report named them. */
export function byPackage(files: readonly FileCoverage[]): PackageCoverage[] {
  const out = new Map<string, PackageCoverage>();
  for (const f of files) {
    const p = out.get(f.package) ?? { pkg: f.package, covered: 0, total: 0, files: [] };
    p.covered += f.covered;
    p.total += f.total;
    p.files.push(f);
    out.set(f.package, p);
  }
  return [...out.values()];
}

/** Whether a run configuration can run in the test runner. The host reads the command again. */
export function whyNoTests(run: Pick<RunConfig, "command">): string | undefined {
  return testCommand.test(run.command) ? undefined : "Only a go test, node --test, vitest or pytest command runs in the test runner.";
}

/** The test function a line of a _test.go file declares, if one. */
export function testFuncOf(line: string): string | undefined {
  const name = /^func ((?:Test|Fuzz|Example)\w*)\(/.exec(line)?.[1];
  return name === "TestMain" ? undefined : name;
}

/** The nodes to list, depth first, each with its depth; with passed hidden, a passed node is left out with what is under it. */
export function listed(nodes: readonly TestNode[], passedShown: boolean): { node: TestNode; depth: number }[] {
  const under = new Map<number, TestNode[]>();
  for (const n of nodes) {
    const siblings = under.get(n.parent ?? 0);
    if (siblings) siblings.push(n);
    else under.set(n.parent ?? 0, [n]);
  }
  const out: { node: TestNode; depth: number }[] = [];
  const walk = (parent: number, depth: number) => {
    for (const n of under.get(parent) ?? []) {
      if (!passedShown && n.state === "pass") continue;
      out.push({ node: n, depth });
      walk(n.id, depth + 1);
    }
  };
  walk(0, 0);
  return out;
}

/**
 * How a run of the history differs from the run before it of the same
 * configuration, or of the same test without one: the tests that failed now
 * and not then, and those that failed then and not now. With no run before,
 * neither.
 */
export function historyDiff(runs: readonly TestHistoryEntry[], i: number): { newly: TestRef[]; fixed: TestRef[] } {
  const e = runs[i]!;
  const same = (o: TestHistoryEntry) => (e.config ? o.config === e.config : !o.config && o.summary.title === e.summary.title);
  const before = runs.slice(i + 1).find(same);
  if (!before) return { newly: [], fixed: [] };
  const key = (r: TestRef) => `${r.package}\n${r.test}`;
  const was = new Set(before.failed.map(key));
  const now = new Set(e.failed.map(key));
  return { newly: e.failed.filter((r) => !was.has(key(r))), fixed: before.failed.filter((r) => !now.has(key(r))) };
}

/** When a run started: the time today, or the day and time before. */
export function startedText(iso: string, now = new Date()): string {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return iso;
  const time = `${String(at.getHours()).padStart(2, "0")}:${String(at.getMinutes()).padStart(2, "0")}`;
  return at.toDateString() === now.toDateString() ? time : `${at.toLocaleDateString(undefined, { day: "numeric", month: "short" })} ${time}`;
}
