// What the editor's gutter can run, read from a file's lines: Go test
// functions, a Go program's func main, node --test or vitest test cases, and
// pytest's test functions and Test classes.
import type { RunConfig } from "../../../proto/ts/proto.ts";
import { dirOf } from "../files/ops.ts";
import { pytestCommand, testFuncOf, whyNoTests, type Tests } from "./tests.ts";

/**
 * A line, from 1, that declares something to run, with its name in parts. A
 * line with no name declares something that cannot be run, and ends the one
 * above it: the caret's test is the nearest line above with a name, if no
 * line without one comes first.
 */
export interface Found {
  line: number;
  name?: string[];
}

/** What a file's run marks are read with. */
export type Finder = (lines: Iterable<string>) => Found[];

/** What a file's run marks offer: how they are found, and what each runs. */
export interface RunActions {
  find: Finder;
  run(name: string[], how: "run" | "debug"): void;
  items(name: string[]): { label: string; run: () => void }[];
}

/** The parts a test's name may have: proto.MaxTestNameParts. */
const maxParts = 20;

/** Each func of a _test.go file, named when it is a test. */
export const goTests: Finder = (lines) => {
  const out: Found[] = [];
  let n = 0;
  for (const text of lines) {
    n++;
    if (!text.startsWith("func ")) continue;
    const test = testFuncOf(text);
    out.push({ line: n, name: test ? [test] : undefined });
  }
  return out;
};

/** Each func of a Go file, func main named when the package is main. */
export const goMain: Finder = (lines) => {
  const out: Found[] = [];
  let main = false;
  let n = 0;
  for (const text of lines) {
    n++;
    if (/^package main\b/.test(text)) main = true;
    if (text.startsWith("func ")) out.push({ line: n, name: main && /^func main\(\)/.test(text) ? ["main"] : undefined });
  }
  return out;
};

// describe, suite, test and it, maybe with .only, .skip, .todo or
// .concurrent, called with a quoted name first.
const call = /^(\s*)(describe|suite|test|it)(?:\.(?:only|skip|todo|concurrent))?\s*\(\s*(["'`])(.*?)\3\s*[,)]/;

/**
 * Each test and suite of a node --test or vitest file, a test named by its
 * suites' names and its own. A suite holds the calls indented further than it
 * until one is not. A name the file builds, such as a template with ${} or a
 * string with an escape, cannot be read, and neither can the tests under it.
 */
export const jsTests: Finder = (lines) => {
  const out: Found[] = [];
  const suites: { indent: number; name: string | undefined }[] = [];
  let n = 0;
  for (const text of lines) {
    n++;
    const m = call.exec(text);
    if (!m) continue;
    const [, space, kind, quote, raw] = m;
    const indent = space!.length;
    while (suites.length && suites.at(-1)!.indent >= indent) suites.pop();
    const name = /\\/.test(raw!) || (quote === "`" && raw!.includes("${")) || !raw ? undefined : raw;
    if (kind === "describe" || kind === "suite") {
      suites.push({ indent, name });
      out.push({ line: n });
      continue;
    }
    const parts = [...suites.map((s) => s.name), name];
    out.push({ line: n, name: parts.every((p) => p !== undefined) && parts.length <= maxParts ? (parts as string[]) : undefined });
  }
  return out;
};

// A def or class, with its indent and name.
const pyBlock = /^(\s*)(?:async\s+)?(def|class)\s+(\w+)/;

/**
 * Each test function and Test class of a pytest file, a test named by its
 * classes' names and its own, as its node id has them. A def or class that
 * pytest would not collect ends the one above, and hides what it holds.
 */
export const pyTests: Finder = (lines) => {
  const out: Found[] = [];
  const blocks: { indent: number; name: string | undefined }[] = [];
  let n = 0;
  for (const text of lines) {
    n++;
    const m = pyBlock.exec(text);
    if (!m) continue;
    const [, space, kind, name] = m;
    const indent = space!.length;
    while (blocks.length && blocks.at(-1)!.indent >= indent) blocks.pop();
    const inside = blocks.every((b) => b.name !== undefined);
    const collected = inside && (kind === "class" ? name!.startsWith("Test") : name!.startsWith("test"));
    const parts = [...blocks.map((b) => b.name!), name!];
    if (kind === "class") blocks.push({ indent, name: collected ? name : undefined });
    out.push({ line: n, name: collected && parts.length <= maxParts ? parts : undefined });
  }
  return out;
};

/** Whether a file is one pytest would take as a test file. */
export const isPyTest = (path: string) => /(^|\/)test_[^/]*\.py$|_test\.py$/.test(path);

/** Whether a file is one node --test or vitest would take as a test file. */
export const isJsTest = (path: string) => /\.[cm]?[jt]sx?$/i.test(path) && /(^|\/)(test|tests|__tests__)\/|[._-](test|spec)\.[cm]?[jt]sx?$/i.test(path);

/** The finder of a file's run marks, if it has any. */
export function finderOf(path: string): Finder | undefined {
  if (path.endsWith("_test.go")) return goTests;
  if (path.endsWith(".go")) return goMain;
  if (isJsTest(path)) return jsTests;
  if (isPyTest(path)) return pyTests;
  return undefined;
}

/** The nearest named line at or above line, if no line without a name comes first. */
export function foundAt(found: readonly Found[], line: number): string[] | undefined {
  for (let i = found.length - 1; i >= 0; i--) if (found[i]!.line <= line) return found[i]!.name;
  return undefined;
}

/**
 * The configuration that runs the Go program in dir, a folder of the
 * checkout: go run . in that folder, or go run ./dir from the top.
 */
export function mainConfig(runs: readonly RunConfig[], dir: string): RunConfig | undefined {
  return runs.find((r) => {
    const target = /^go run (\S+)$/.exec(r.command.trim())?.[1];
    if (target !== "." && !target?.startsWith("./")) return false;
    const under = target.slice(2).replace(/\/$/, "");
    return under ? !r.folder && under === dir : (r.folder ?? "") === dir;
  });
}

/** A new configuration for the Go program in dir. */
export const newMainConfig = (dir: string): RunConfig => ({ id: "", name: dir ? `go run ${dir}` : "go run .", command: "go run .", ...(dir && { folder: dir }) });

/** Whether a configuration runs pytest, or node --test or vitest. */
const runsPytest = (r: RunConfig) => pytestCommand.test(r.command);
const runsJs = (r: RunConfig) => whyNoTests(r) === undefined && !/^\s*go\s/.test(r.command) && !runsPytest(r);

/**
 * The configuration to run a test file's tests with: of those of its kind
 * whose folder holds the file, the one with the deepest folder.
 */
export function testConfig(runs: readonly RunConfig[], path: string, find: Finder): RunConfig | undefined {
  const kind = find === pyTests ? runsPytest : runsJs;
  const holds = (r: RunConfig) => !r.folder || path.startsWith(r.folder.replace(/\/$/, "") + "/");
  return runs.filter((r) => kind(r) && holds(r)).sort((a, b) => (b.folder ?? "").length - (a.folder ?? "").length)[0];
}

/** The name of something to run, as titles and menus say it. */
export const nameText = (name: readonly string[]) => name.join(" > ");

/** What run marks need from the window. */
export interface RunWindow {
  tests: Pick<Tests, "startOne" | "start">;
  debug: { startTest(dir: string, test: string): Promise<void>; start(run: RunConfig): Promise<void> };
  runs: { start(run: RunConfig): Promise<void>; save(run: RunConfig): Promise<void> };
  /** The project's run configurations. */
  configs(): readonly RunConfig[];
  attempt(action: () => Promise<unknown>): Promise<boolean>;
  say(text: string): void;
  /** Opens the list of run configurations. */
  showRuns(): void;
}

/** What the run marks of the file at path offer, if it has any. */
export function runActions(w: RunWindow, path: string): RunActions | undefined {
  const find = finderOf(path);
  const dir = dirOf(path);
  if (find === goTests) {
    const run = (name: string[], how: "run" | "debug") => void (how === "run" ? w.tests.startOne(dir, name[0]!) : w.debug.startTest(dir, name[0]!));
    return {
      find,
      run,
      items: (name) => [
        { label: `Run ${name[0]}`, run: () => run(name, "run") },
        { label: `Debug ${name[0]}`, run: () => run(name, "debug") },
      ],
    };
  }
  if (find === goMain) {
    // The folder's configuration, made first if it has none.
    const run = (_: string[], how: "run" | "debug") =>
      void w.attempt(async () => {
        if (!mainConfig(w.configs(), dir)) await w.runs.save(newMainConfig(dir));
        const c = mainConfig(w.configs(), dir);
        if (c) await (how === "run" ? w.runs.start(c) : w.debug.start(c));
      });
    return {
      find,
      run,
      items: (name) => {
        const label = (mainConfig(w.configs(), dir) ?? newMainConfig(dir)).name;
        return [
          { label: `Run ${label}`, run: () => run(name, "run") },
          { label: `Debug ${label}`, run: () => run(name, "debug") },
        ];
      },
    };
  }
  if (find === jsTests || find === pyTests) {
    // The test runner's name of the test: a pytest node id's, or vitest's.
    const sep = find === pyTests ? "::" : " > ";
    const run = (name: string[], how: "run" | "debug") => {
      if (how === "debug") return w.say("The debugger runs Go programs and tests. Use Run for this one.");
      const c = testConfig(w.configs(), path, find);
      if (!c) {
        w.showRuns();
        return w.say(find === pyTests ? "To run this test, add a pytest run configuration." : "To run this test, add a node --test or vitest run configuration.");
      }
      void w.tests.start(c, [{ package: path, test: name.join(sep), name }]);
    };
    return { find, run, items: (name) => [{ label: `Run ${nameText(name)}`, run: () => run(name, "run") }] };
  }
  return undefined;
}
