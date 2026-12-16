// The dock's Tests view: the latest run's packages, tests and subtests with
// how each went and how long it took, and the output of the one chosen, with
// the files and lines it names linked to the editor. Names and output come
// from the tests, so control and bidirectional characters in them are shown,
// not obeyed.
import type { ComponentChildren } from "preact";
import { memo } from "../app/memo.ts";
import { useCallback, useMemo, useRef } from "preact/hooks";
import type { TestNode, TestRef, TestTree } from "../../../proto/ts/proto.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { DockHead } from "../app/DockHead.tsx";
import { useStore } from "../app/store.ts";
import { useRoving } from "../app/roving.ts";
import { listKeyDown } from "../app/arrows.ts";
import { visible } from "../app/text.ts";
import { baseOf } from "../files/paths.ts";
import { Button, Checkbox, Placeholder } from "../controls/index.ts";
import { copyItem, useMenu, type MenuItem } from "../app/bits.tsx";
import { byPackage, countsText, coverageNode, coverageSaid, coverageTotal, elapsedText, historyDiff, listed, nodeName, percentText, pickOf, places, startedText } from "./tests.ts";

const marks: Record<string, string> = { pass: "✓", fail: "✗", skip: "–", running: "…", stopped: "■" };
const said: Record<string, string> = { pass: "passed", fail: "failed", skip: "skipped", running: "running", stopped: "stopped" };

export function TestsDock() {
  const app = useApp();
  const { summary, tree, chosen, passedShown, coverage, coverageShown, historyShown } = useStore(app.desk.tests.store);
  useAppPick("projects", "projectId");
  const rerunOnSave = !!app.project?.rerunOnSave;
  const running = summary?.state === "running";
  const ran = tree?.summary.run ? tree : undefined;
  const failed = !!summary?.counts.failed || !!ran?.nodes.some((n) => n.state === "fail");
  const node = chosen ? ran?.nodes[chosen - 1] : undefined;
  return (
    <section class="dock" aria-label="Tests">
      <DockHead title={summary?.title ? `Tests: ${visible(summary.title)}` : "Tests"} hide="Hide tests">
        <div class="debug-steps" role="toolbar" aria-label="Tests">
          <OwnerButton small label={node ? `Run ${nodeName(node)} again` : "Run again"} disabledReason={ran ? undefined : "No tests have run"} onClick={() => void app.desk.tests.rerun(node && [pickOf(node)])}>
            {node ? "Rerun this" : "Rerun"}
          </OwnerButton>
          <OwnerButton small disabledReason={failed ? undefined : "No test failed"} onClick={() => void app.desk.tests.rerunFailed()}>
            Rerun failed
          </OwnerButton>
          <OwnerButton small variant="danger" disabledReason={running ? undefined : "No tests are running"} onClick={() => void app.desk.tests.stop()}>
            Stop
          </OwnerButton>
          <OwnerButton small pressed={historyShown} onClick={() => void app.desk.tests.showHistory(!historyShown)}>
            History
          </OwnerButton>
          <Checkbox label="Rerun on save" checked={rerunOnSave} disabledReason={app.whyReadOnly ?? (app.project ? undefined : "Open a project first")} onChange={(on) => void app.desk.tests.setRerunOnSave(on)} />
          <Checkbox label="Show passed" checked={passedShown} onChange={(on) => app.desk.tests.showPassed(on)} />
          {coverage && <Checkbox label="Show coverage in the editor" checked={coverageShown} onChange={(on) => app.desk.tests.showCoverage(on)} />}
        </div>
        <span class="debug-state muted">
          {countsText(summary)}
          {coverageSaid(summary, coverage) && `. ${coverageSaid(summary, coverage)}`}
        </span>
      </DockHead>
      {historyShown ? (
        <History />
      ) : ran ? (
        <div class="debug-body">
          <TestList tree={ran} />
          {chosen === coverageNode ? <CoverageList /> : <Output tree={ran} />}
        </div>
      ) : (
        <div class="dock-empty">
          <Placeholder>{countsText(summary)}</Placeholder>
          {!summary && (
            <div class="actions">
              <Button small onClick={() => app.open({ kind: "runs" })}>
                Run configurations
              </Button>
            </div>
          )}
        </div>
      )}
    </section>
  );
}

function TestList({ tree }: { tree: TestTree }) {
  const app = useApp();
  const { chosen, passedShown, coverage } = useStore(app.desk.tests.store);
  const total = coverage && coverageTotal(coverage.data.files);
  // One Tab stop; Up and Down move through the tests.
  const box = useRef<HTMLUListElement>(null);
  useRoving(box, ".tests-node");
  const keyDown = useCallback((e: KeyboardEvent) => listKeyDown(e, box.current, ".tests-node"), []);
  // A run's tree is read again whole as each test ends: the rows are worked
  // out again only then, and a row redraws only if what it shows changed.
  const rows = useMemo(() => listed(tree.nodes, passedShown), [tree.nodes, passedShown]);
  // A test's menu: run it again, find where it is written, or copy its name.
  const itemsOf = (n: TestNode): MenuItem[] => [
    { label: "Run again", owner: true, disabled: app.readOnly, run: () => void app.desk.tests.rerun([pickOf(n)]) },
    ...(n.test ? [{ label: "Go to the test", run: () => app.store.set({ command: { chip: "Symbols", query: n.test!.split("/")[0]! } }) }] : []),
    copyItem("Copy name", n.test ?? n.package, (t) => app.say(t)),
  ];
  const menu = useMenu();
  menu.offer(() => {
    const n = tree.nodes.find((x) => String(x.id) === menu.inHand());
    return n && { what: visible(nodeName(n)), items: itemsOf(n) };
  });
  // The same function each time, so a row is not drawn again for it.
  const latest = useRef({ menu, itemsOf, nodes: tree.nodes });
  latest.current = { menu, itemsOf, nodes: tree.nodes };
  const openMenu = useCallback((e: Event, id: number) => {
    const n = latest.current.nodes.find((x) => x.id === id);
    if (n) latest.current.menu.open(e, latest.current.itemsOf(n));
  }, []);
  return (
    <div class="debug-frames tests-list">
      {menu.node}
      <ul aria-label="Tests" ref={box} onFocusIn={menu.hold}>
        <li>
          <button type="button" class={chosen === 0 ? "tests-node on" : "tests-node"} data-key="0" aria-current={chosen === 0 ? "true" : undefined} onKeyDown={keyDown} onClick={() => void app.desk.tests.choose(0)}>
            <span class="muted">All output</span>
          </button>
        </li>
        {total && (
          <li>
            <button
              type="button"
              class={chosen === coverageNode ? "tests-node on" : "tests-node"}
              data-key={String(coverageNode)}
              aria-current={chosen === coverageNode ? "true" : undefined}
              onKeyDown={keyDown}
              onClick={() => void app.desk.tests.choose(coverageNode)}
            >
              <span class="muted">Coverage</span>
              <span class="muted">{coverage.data.unread ? "None" : percentText(total.covered, total.total)}</span>
            </button>
          </li>
        )}
        {rows.map(({ node: n, depth }) => (
          <TestRow key={n.id} id={n.id} state={n.state} name={nodeName(n)} elapsed={n.elapsed} depth={depth} chosen={n.id === chosen} keyDown={keyDown} menu={openMenu} />
        ))}
      </ul>
      {tree.cut && <p class="muted tests-cut">The run had more tests than are listed.</p>}
    </div>
  );
}

/** One row of the tree, by the values it shows, so that it redraws only when one changes. */
const TestRow = memo(function TestRow(p: {
  id: number;
  state: string;
  name: string;
  elapsed: number | undefined;
  depth: number;
  chosen: boolean;
  keyDown: (e: KeyboardEvent) => void;
  menu: (e: Event, id: number) => void;
}) {
  const app = useApp();
  return (
    <li data-menu-key={String(p.id)} onContextMenu={(e) => p.menu(e, p.id)}>
      <button
        type="button"
        class={p.chosen ? "tests-node on" : "tests-node"}
        data-key={String(p.id)}
        onKeyDown={p.keyDown}
        aria-current={p.chosen ? "true" : undefined}
        style={{ paddingLeft: `calc(var(--s-8) + ${p.depth * 1.5}em)` }}
        onClick={() => void app.desk.tests.choose(p.id)}
      >
        <span>
          <span class={`tests-mark tests-${p.state}`} aria-hidden="true">
            {marks[p.state] ?? "?"}
          </span>
          <span class="sr">{said[p.state] ?? p.state}: </span> {visible(p.name)}
        </span>
        {p.elapsed !== undefined && p.state !== "running" && <span class="muted">{elapsedText(p.elapsed)}</span>}
      </button>
    </li>
  );
});

/**
 * The latest coverage run's share of statements covered, by package and
 * then by file. A file opens in the editor, with its lines marked.
 */
function CoverageList() {
  const app = useApp();
  const { coverage } = useStore(app.desk.tests.store);
  if (!coverage) return <Placeholder>No run with coverage has finished yet.</Placeholder>;
  const { data, checkout } = coverage;
  if (data.unread) return <Placeholder>No coverage: {visible(data.unread)}</Placeholder>;
  if (!data.files.length) return <Placeholder>The tests covered no files of this folder.</Placeholder>;
  return (
    <div class="debug-vars tests-output">
      {data.cut && <p class="muted">Only part of the report is listed.</p>}
      <table class="table tests-coverage">
        <thead>
          <tr>
            <th>Package or file</th>
            <th>Statements covered</th>
          </tr>
        </thead>
        <tbody>
          {byPackage(data.files).map((p) => [
            <tr key={`p ${p.pkg}`}>
              <th scope="row">{visible(p.pkg)}</th>
              <td>{percentText(p.covered, p.total)}</td>
            </tr>,
            ...p.files.map((f) => (
              <tr key={`f ${f.path}`}>
                <td class="tests-coverage-file">
                  <a href="#" onClick={(e) => (e.preventDefault(), app.open({ kind: "file", path: f.path, checkout }))}>
                    {visible(baseOf(f.path))}
                  </a>
                </td>
                <td>
                  {percentText(f.covered, f.total)} <span class="muted">({f.covered} of {f.total})</span>
                </td>
              </tr>
            )),
          ])}
        </tbody>
      </table>
    </div>
  );
}

/** The chosen node's output, with the files and lines it names as links. */
function Output({ tree }: { tree: TestTree }) {
  const app = useApp();
  const { chosen, output } = useStore(app.desk.tests.store);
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

/** A few tests by name, and how many more. */
function testsText(refs: readonly TestRef[], more = false): string {
  const shown = refs.slice(0, 5).map((r) => visible(r.test));
  const rest = refs.length - shown.length;
  return shown.join(", ") + (rest > 0 || more ? ` and ${more ? "more" : `${rest} more`}` : "");
}

/** The project's latest ended runs, newest first, each with what changed since the run before it. */
function History() {
  const app = useApp();
  const { history, historyFailed } = useStore(app.desk.tests.store);
  if (!history && historyFailed) return <Placeholder action={{ label: "Try again", run: () => void app.desk.tests.showHistory(true) }}>The earlier runs could not be read.</Placeholder>;
  if (!history) return <Placeholder>Reading earlier runs...</Placeholder>;
  if (history.length === 0) return <Placeholder>No test run has ended yet.</Placeholder>;
  return (
    <ul class="tests-history" aria-label="Earlier runs">
      {history.map((e, i) => {
        const { newly, fixed } = historyDiff(history, i);
        return (
          <li key={e.summary.run}>
            <div>
              <b>{visible(e.summary.title ?? "Tests")}</b> <span class="muted">{startedText(e.started)}, took {elapsedText(e.elapsed)}</span>
            </div>
            <div>{countsText(e.summary)}</div>
            {newly.length > 0 && <div class="is-error">Newly failing: {testsText(newly)}</div>}
            {fixed.length > 0 && <div>Fixed: {testsText(fixed)}</div>}
            {e.failed.length > 0 && newly.length < e.failed.length && <div class="muted">Failed: {testsText(e.failed, e.moreFailed)}</div>}
            {e.slowest.length > 0 && <div class="muted">Slowest: {e.slowest.map((r) => `${visible(r.test)} ${elapsedText(r.elapsed ?? 0)}`).join(", ")}</div>}
          </li>
        );
      })}
    </ul>
  );
}
