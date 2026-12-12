// The fake host's test runner: each run answers with the tests in results,
// those a rerun picks or a one-test run names, all at once a moment after it
// starts, or with hang, only when stopped. Packages are under example.com/m,
// in the folder of the same name. A run with coverage gives coverage.
import type { Coverage, Events, RunConfig, TestHistoryEntry, TestNode, TestPick, TestSummary, TestTree } from "../../../proto/ts/proto.ts";
import { whyNoCoverage, whyNoTests } from "../testing/tests.ts";
import { HostError } from "./transport.ts";

export interface FakeTestsHost {
  run(projectId: string, id: string): RunConfig | undefined;
  emit<E extends keyof Events>(event: E, data: Events[E]): void;
}

/** A test as a run reports it: its state, time and output. */
export interface FakeTest {
  package: string;
  test?: string;
  state: string;
  elapsed?: number;
  output?: string;
}

export const fakeModule = "example.com/m";

export class FakeTests {
  results: FakeTest[] = [];
  coverage: Coverage = { files: [] };
  /** What tests.history answers. */
  history: TestHistoryEntry[] = [];
  /** A run goes on until it is stopped. */
  hang = false;
  /** What each run was asked to run: its configuration or folder, and the tests picked. */
  started: { config?: string; dir?: string; only?: TestPick[]; coverage?: boolean }[] = [];
  #runs = new Map<string, { tree: TestTree; out: string[] }>();
  #h: FakeTestsHost;
  #n = 0;

  constructor(h: FakeTestsHost) {
    this.#h = h;
  }

  answer(method: string, p: any): unknown {
    switch (method) {
      case "tests.start": {
        const run = this.#h.run(p.projectId, p.id);
        if (!run) throw new HostError("not_found", "that run configuration is gone");
        if (run.command !== p.command) throw new HostError("conflict", `${run.name} has changed since it was shown; check the command and run it again`);
        if (whyNoTests(run)) throw new HostError("invalid", "only a go test, node --test or vitest command runs in the test runner");
        if (p.coverage && whyNoCoverage(run)) throw new HostError("invalid", "coverage runs for go test and vitest configurations");
        this.started.push({ config: run.id, ...(p.only && { only: p.only }), ...(p.coverage && { coverage: true }) });
        const picked = (t: FakeTest) => !p.only || p.only.some((o: TestPick) => o.package === t.package && (!o.test || !t.test || t.test === o.test || t.test?.startsWith(o.test + "/") || o.test.startsWith(t.test + "/")));
        return this.#begin(p, run.name, { config: run.id, folder: run.folder ?? "", ...(p.coverage && { coverage: true }) }, this.results.filter(picked));
      }
      case "tests.startOne": {
        if (!/^(Test|Fuzz|Example)\w*(\/|$)/.test(p.test)) throw new HostError("invalid", "name a test function, such as TestParse");
        this.started.push({ dir: p.dir, only: [{ package: "", test: p.test }] });
        const pkg = p.dir ? `${fakeModule}/${p.dir}` : fakeModule;
        const named = (t: FakeTest) => t.package === pkg && (!t.test || t.test === p.test || t.test.startsWith(p.test + "/") || p.test.startsWith(t.test + "/"));
        return this.#begin(p, p.test, { dir: p.dir, folder: p.dir }, this.results.filter(named));
      }
      case "tests.history":
        return { runs: this.history };
      case "tests.status":
        return this.#runs.get(p.projectId)?.tree ?? { summary: { projectId: p.projectId, run: "", state: "", counts: { passed: 0, failed: 0, skipped: 0, running: 0 } }, folder: "", nodes: [] };
      case "tests.stop": {
        const r = this.#runs.get(p.projectId);
        if (!r || r.tree.summary.run !== p.run) throw new HostError("not_found", "that test run is gone");
        if (r.tree.summary.state === "running") this.#end(r, "stopped");
        return {};
      }
      case "tests.coverage": {
        const r = this.#runs.get(p.projectId);
        if (!r || r.tree.summary.run !== p.run) throw new HostError("not_found", "that test run is gone");
        if (!r.tree.coverage) throw new HostError("not_found", "that run did not measure coverage");
        if (r.tree.summary.state === "running") throw new HostError("unavailable", "the coverage is ready once the run ends");
        return this.coverage;
      }
      case "tests.output": {
        const r = this.#runs.get(p.projectId);
        if (!r || r.tree.summary.run !== p.run) throw new HostError("not_found", "that test run is gone");
        if (p.node < 0 || p.node > r.tree.nodes.length) throw new HostError("not_found", "that test is not in the run");
        return { text: r.out[p.node] ?? "" };
      }
    }
    throw new HostError("not_found", `no method ${method}`);
  }

  #begin(p: { projectId: string; checkout?: string }, title: string, what: Partial<TestTree>, tests: FakeTest[]) {
    const old = this.#runs.get(p.projectId);
    if (old?.tree.summary.state === "running") this.#end(old, "stopped");
    const summary: TestSummary = { projectId: p.projectId, run: `t${++this.#n}`, state: "running", counts: { passed: 0, failed: 0, skipped: 0, running: 0 }, title, ...(p.checkout && { checkout: p.checkout }) };
    const r = { tree: { summary, nodes: [] as TestNode[], dirs: {} as Record<string, string>, folder: "", ...what }, out: [""] };
    this.#runs.set(p.projectId, r);
    this.#h.emit("tests.changed", { ...summary });
    setTimeout(() => {
      if (r.tree.summary.state !== "running") return;
      for (const t of tests) {
        const parent = t.test ? r.tree.nodes.find((n) => n.package === t.package && n.test === (t.test!.includes("/") ? t.test!.slice(0, t.test!.lastIndexOf("/")) : undefined)) : undefined;
        r.tree.nodes.push({ id: r.tree.nodes.length + 1, ...(parent && { parent: parent.id }), package: t.package, ...(t.test && { test: t.test }), name: t.test ? t.test.slice(t.test.lastIndexOf("/") + 1) : t.package, state: this.hang ? "running" : t.state, ...(t.elapsed !== undefined && { elapsed: t.elapsed }) });
        r.out.push(t.output ?? "");
        if (!t.test) r.tree.dirs![t.package] = t.package.slice(fakeModule.length + 1);
      }
      if (this.hang) return this.#tell(r);
      this.#end(r, "done", tests.some((t) => t.state === "fail") ? 1 : 0);
    }, 0);
    return { run: summary.run };
  }

  #end(r: { tree: TestTree }, state: string, exitCode = -1) {
    for (const n of r.tree.nodes) if (n.state === "running") n.state = "stopped";
    r.tree.summary = { ...r.tree.summary, state, exitCode };
    this.#tell(r);
  }

  #tell(r: { tree: TestTree }) {
    const n = r.tree.nodes.filter((x) => x.test);
    const count = (s: string) => n.filter((x) => x.state === s).length;
    r.tree.summary = { ...r.tree.summary, counts: { passed: count("pass"), failed: count("fail"), skipped: count("skip"), running: count("running") } };
    this.#h.emit("tests.changed", { ...r.tree.summary });
  }
}
