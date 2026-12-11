// The dock's Tests view: the latest run's packages, tests and subtests with
// how each went and how long it took, and the output of the one chosen, with
// the files and lines it names linked to the editor. Names and output come
// from the tests, so control and bidirectional characters in them are shown,
// not obeyed.
import type { ComponentChildren } from "preact";
import type { TestNode, TestTree } from "../../../proto/ts/proto.ts";
import { useApp } from "../app/ctx.ts";
import { useStore } from "../app/store.ts";
import { visible } from "../app/text.ts";
import { Button, Placeholder } from "../controls/index.ts";
import { countsText, elapsedText, nodeName, pickOf, places } from "./tests.ts";

const marks: Record<string, string> = { pass: "✓", fail: "✗", skip: "–", running: "…", stopped: "■" };
const said: Record<string, string> = { pass: "passed", fail: "failed", skip: "skipped", running: "running", stopped: "stopped" };

/** The nodes to list, depth first, each with its depth; with passed hidden, a passed node is left out with what is under it. */
export function listed(nodes: readonly TestNode[], passedShown: boolean): { node: TestNode; depth: number }[] {
  const under = new Map<number, TestNode[]>();
  for (const n of nodes) under.set(n.parent ?? 0, [...(under.get(n.parent ?? 0) ?? []), n]);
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

export function TestsDock(p: { children?: ComponentChildren }) {
  const app = useApp();
  const { summary, tree, chosen, passedShown } = useStore(app.tests.store);
  const running = summary?.state === "running";
  const ran = tree?.summary.run ? tree : undefined;
  const failed = !!summary?.counts.failed || !!ran?.nodes.some((n) => n.state === "fail");
  const node = chosen ? ran?.nodes[chosen - 1] : undefined;
  return (
    <section class="dock" aria-label="Tests">
      {p.children}
      <div class="dock-head">
        <h2>{summary?.title ? `Tests: ${visible(summary.title)}` : "Tests"}</h2>
        <div class="debug-steps" role="toolbar" aria-label="Tests">
          <Button small label={node ? `Run ${nodeName(node)} again` : "Run again"} disabledReason={ran ? undefined : "No tests have run"} onClick={() => void app.tests.rerun(node && [pickOf(node)])}>
            {node ? "Rerun this" : "Rerun"}
          </Button>
          <Button small disabledReason={failed ? undefined : "No test failed"} onClick={() => void app.tests.rerunFailed()}>
            Rerun failed
          </Button>
          <Button small variant="danger" disabledReason={running ? undefined : "No tests are running"} onClick={() => void app.tests.stop()}>
            Stop
          </Button>
          <label class="tests-passed">
            <input type="checkbox" checked={passedShown} onChange={(e) => app.tests.showPassed(e.currentTarget.checked)} /> Show passed
          </label>
        </div>
        <span class="debug-state muted" role="status">
          {countsText(summary)}
        </span>
        <span class="grow" />
        <button type="button" class="icon-btn" aria-label="Hide tests" onClick={() => app.setSizes({ dockOpen: false })}>
          ×
        </button>
      </div>
      {ran ? (
        <div class="debug-body">
          <TestList tree={ran} />
          <Output tree={ran} />
        </div>
      ) : (
        <Placeholder>{countsText(summary)}</Placeholder>
      )}
    </section>
  );
}

function TestList({ tree }: { tree: TestTree }) {
  const app = useApp();
  const { chosen, passedShown } = useStore(app.tests.store);
  return (
    <div class="debug-frames tests-list">
      <ul aria-label="Tests">
        <li>
          <button type="button" class={chosen === 0 ? "on" : ""} aria-current={chosen === 0 ? "true" : undefined} onClick={() => void app.tests.choose(0)}>
            <span class="muted">All output</span>
          </button>
        </li>
        {listed(tree.nodes, passedShown).map(({ node: n, depth }) => (
          <li key={n.id}>
            <button
              type="button"
              class={n.id === chosen ? "on" : ""}
              aria-current={n.id === chosen ? "true" : undefined}
              style={{ paddingLeft: `calc(var(--s-8) + ${depth * 1.5}em)` }}
              onClick={() => void app.tests.choose(n.id)}
            >
              <span>
                <span class={`tests-mark tests-${n.state}`} aria-label={said[n.state] ?? n.state}>
                  {marks[n.state] ?? "?"}
                </span>{" "}
                {visible(nodeName(n))}
              </span>
              {n.elapsed !== undefined && n.state !== "running" && <span class="muted">{elapsedText(n.elapsed)}</span>}
            </button>
          </li>
        ))}
      </ul>
      {tree.cut && <p class="muted tests-cut">The run had more tests than are listed.</p>}
    </div>
  );
}

/** The chosen node's output, with the files and lines it names as links. */
function Output({ tree }: { tree: TestTree }) {
  const app = useApp();
  const { chosen, output } = useStore(app.tests.store);
  if (chosen === undefined) return <Placeholder>Choose a test to see its output.</Placeholder>;
  if (!output) return <div class="debug-vars" />;
  const node = chosen ? tree.nodes[chosen - 1] : undefined;
  const text = output.text.replace(/\r\n/g, "\n");
  const parts: ComponentChildren[] = [];
  let at = 0;
  for (const p of places(text, node && tree.dirs?.[node.package], tree.folder)) {
    parts.push(visible(text.slice(at, p.from)));
    parts.push(
      <a key={p.from} href="#" onClick={(e) => (e.preventDefault(), app.open({ kind: "file", path: p.path, checkout: tree.summary.checkout ?? "", line: p.line }))}>
        {visible(text.slice(p.from, p.to))}
      </a>,
    );
    at = p.to;
  }
  parts.push(visible(text.slice(at)));
  return (
    <div class="debug-vars tests-output">
      {output.cut && <p class="muted">The start of the output is not kept.</p>}
      <pre aria-label="Output">{text ? parts : <span class="muted">No output.</span>}</pre>
    </div>
  );
}
