// Compiles the tests with tsc, then runs them with Node's test runner. No
// network and no browser.
import { execFileSync } from "node:child_process";
import { readdirSync, rmSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const web = fileURLToPath(new URL("..", import.meta.url));
const out = join(web, ".test-out");
const require = createRequire(import.meta.url);
const tsc = join(dirname(require.resolve("typescript/package.json")), "bin", "tsc");
const run = (args) => execFileSync(process.execPath, args, { cwd: web, stdio: "inherit" });

rmSync(out, { recursive: true, force: true });
try {
  run([tsc, "-p", "tsconfig.test.json"]);
  // The output is ES modules, and ../proto/ts has no package.json to say so.
  writeFileSync(join(out, "package.json"), JSON.stringify({ type: "module" }));
  const dir = join(out, "web", "test");
  const tests = readdirSync(dir).filter((f) => f.endsWith(".test.js")).map((f) => join(dir, f));
  if (tests.length === 0) throw new Error("no tests were compiled");
  // Stylesheets that components import load as empty modules (css-stub.mjs).
  run(["--import", "./scripts/css-stub.mjs", "--test", "--test-concurrency=1", ...tests]);
} catch (error) {
  if (error.status === undefined) console.error(error.message);
  process.exitCode = 1;
} finally {
  rmSync(out, { recursive: true, force: true });
}
