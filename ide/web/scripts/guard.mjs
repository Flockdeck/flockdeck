// Loaded into every test process by test.mjs (--import), it keeps a test
// that runs away from taking the machine's memory.
//
// A failed assert.equal on a DOM node once grew a test process past 20 GB.
// node's assert inspects the node whole, its window and document with it, in
// one synchronous call, and outside the heap that --max-old-space-size caps.
// So, in each test file's process:
// - a worker thread, which runs while the main thread is stuck in that call,
//   reads the whole process's memory (RSS) and ends the process and those it
//   started once it is past TEST_RSS_LIMIT_MB (3072 by default), saying which
//   file and test it was;
// - assert's comparisons refuse a DOM node, or a list of them, before they
//   inspect it: compare nodes with assert.ok(a === b).
import assert from "node:assert";
import { beforeEach } from "node:test";
import { Worker } from "node:worker_threads";

// The runner sets this in the processes it starts for test files, and not in itself.
if (process.env.NODE_TEST_CONTEXT) {
  const limit = Number(process.env.TEST_RSS_LIMIT_MB) || 3072;
  const file = process.argv.slice(1).find((a) => /\.test\.[cm]?js$/.test(a)) ?? process.argv[1] ?? "";
  const watch = new Worker(
    `
    const { parentPort, workerData } = require("node:worker_threads");
    const { writeSync } = require("node:fs");
    const { spawnSync } = require("node:child_process");
    let test = "(before its first test)";
    parentPort.on("message", (name) => (test = name));
    setInterval(() => {
      const mb = Math.round(process.memoryUsage.rss() / 2 ** 20);
      if (mb <= workerData.limit) return;
      writeSync(2, "\\nTest memory watchdog: " + workerData.file + ", test " + JSON.stringify(test) + ", used " + mb + " MB, over the limit of " + workerData.limit + " MB. Ended it and the processes it started.\\n");
      if (process.platform === "win32") spawnSync("taskkill", ["/PID", String(process.pid), "/T", "/F"]);
      else spawnSync("pkill", ["-KILL", "-P", String(process.pid)]);
      process.kill(process.pid, "SIGKILL");
    }, 50);
    `,
    { eval: true, workerData: { limit, file } },
  );
  watch.unref();
  beforeEach((t) => watch.postMessage(t.fullName ?? t.name));

  const isNode = (v) =>
    typeof v === "object" && v !== null && ((typeof v.nodeType === "number" && typeof v.nodeName === "string") || (Array.isArray(v) && v.some(isNode)));
  const names = ["equal", "notEqual", "strictEqual", "notStrictEqual", "deepEqual", "notDeepEqual", "deepStrictEqual", "notDeepStrictEqual"];
  for (const target of [assert, assert.strict]) {
    for (const name of names) {
      const compare = target[name];
      target[name] = function (actual, expected, ...rest) {
        if (isNode(actual) || isNode(expected)) {
          throw new assert.AssertionError({ message: `assert.${name} was given a DOM node, which a failure would print whole: compare nodes with assert.ok(a === b)`, stackStartFn: target[name] });
        }
        return compare.call(this, actual, expected, ...rest);
      };
    }
  }
}
