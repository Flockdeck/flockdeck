// Compiles the tests with tsc, then runs them with Node's test runner. No
// network and no browser. Files run in parallel, one process each, as many
// at once as the machine has cores (TEST_CONCURRENCY sets another number);
// the files in alone then run one at a time, after the rest.
//
// Every run of the tests goes through here, one file's included, so that
// guard.mjs watches each test process's memory and domasserts checks the
// asserts: npm test -- pick.test.ts --name "drops picks". A test file named,
// as pick, pick.test.ts or test/pick.test.js, runs only those, with
// domasserts; --name runs only the tests whose name matches. Other
// arguments are passed to the test runner.
import { execFileSync } from "node:child_process";
import { readdirSync, rmSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { availableParallelism } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

// Files whose checks hold only on an idle machine: they assert times, or wait
// for a quiet link. Counts of renders and of what a window holds do not
// depend on the machine, since settled waits for the timers due, however
// late they run.
const alone = new Set(["multirepo", "slowlink"]);

const web = fileURLToPath(new URL("..", import.meta.url));
const out = join(web, ".test-out");
const require = createRequire(import.meta.url);
const tsc = join(dirname(require.resolve("typescript/package.json")), "bin", "tsc");
const run = (args, env = process.env) => execFileSync(process.execPath, args, { cwd: web, stdio: "inherit", env });
// Each test process may use at most this much heap, so one that runs away
// fails instead of taking the machine's memory: a failed assert.equal on a
// DOM node once grew one past 20 GB. The test runner's children inherit it.
const capped = { ...process.env, NODE_OPTIONS: `${process.env.NODE_OPTIONS ?? ""} --max-old-space-size=2048`.trim() };
const cores = Number(process.env.TEST_CONCURRENCY) || availableParallelism();

/** The files named, as their names without .test.js, and the arguments for the test runner. */
function readArgs(argv) {
  const files = [];
  const pass = [];
  for (let i = 0; i < argv.length; i++) {
    const a = argv[i];
    if (a === "--name") pass.push(`--test-name-pattern=${argv[++i] ?? ""}`);
    else if (a.startsWith("--name=")) pass.push(`--test-name-pattern=${a.slice("--name=".length)}`);
    else if (!a.startsWith("-")) files.push(a.replace(/^.*[\\/]/, "").replace(/(\.test)?\.[cm]?[jt]s$/, ""));
    else pass.push(a);
  }
  return { files, pass };
}
const { files: named, pass } = readArgs(process.argv.slice(2));
// Both groups run even if the first fails, so one run shows every failure.
let failed = false;
const test = (files, concurrency) => {
  try {
    // Stylesheets that components import load as empty modules (css-stub.mjs).
    run(["--import", "./scripts/css-stub.mjs", "--import", "./scripts/guard.mjs", "--test", `--test-concurrency=${concurrency}`, ...pass, ...files], capped);
  } catch (error) {
    if (error.status === undefined) throw error;
    failed = true;
  }
};

rmSync(out, { recursive: true, force: true });
try {
  run([tsc, "-p", "tsconfig.test.json"]);
  // The output is ES modules, and ../proto/ts has no package.json to say so.
  writeFileSync(join(out, "package.json"), JSON.stringify({ type: "module" }));
  const dir = join(out, "web", "test");
  const names = readdirSync(dir).filter((f) => f.endsWith(".test.js")).map((f) => f.slice(0, -".test.js".length));
  if (names.length === 0) throw new Error("no tests were compiled");
  for (const name of alone) if (!names.includes(name)) throw new Error(`no test file ${name} to run alone`);
  for (const name of named) if (!names.includes(name)) throw new Error(`no test file ${name}`);
  const path = (name) => join(dir, `${name}.test.js`);
  const chosen = named.length ? [...new Set([...named, "domasserts"])] : names;
  const together = chosen.filter((n) => !alone.has(n));
  const apart = chosen.filter((n) => alone.has(n));
  if (together.length) test(together.map(path), cores);
  if (apart.length) test(apart.map(path), 1);
  if (failed) process.exitCode = 1;
} catch (error) {
  if (error.status === undefined) console.error(error.message);
  process.exitCode = 1;
} finally {
  rmSync(out, { recursive: true, force: true });
}
