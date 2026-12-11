// What a session did on its branch: its commits, the files it changed and
// the checks on its head. The desk shows it in a tab and the phone in a
// screen; each passes the places it links to.
import { Fragment } from "preact";
import { Loading } from "../app/bits.tsx";
import { Button, ErrorText, Placeholder } from "../controls/index.ts";
import { plural, visible } from "../app/text.ts";
import { byline, shortId } from "../gitlog/model.ts";
import { branchLine, fileStatText, mergeChecksText } from "./model.ts";
import { useBranchSummary, useChecks } from "./use.ts";
import "./review.css";

export type SummaryLink = { label: string; run: () => void };

export function BranchSummaryView(p: { projectId: string; checkout: string; links: SummaryLink[] }) {
  const { value: s, error } = useBranchSummary(p.checkout, { project: p.projectId });
  const checks = useChecks(p.checkout, { project: p.projectId }).value;
  if (!s) return error ? <ErrorText>{error}</ErrorText> : <Loading text="Reading the branch..." />;
  if (s.total === 0) return <Placeholder>{branchLine(s)}.</Placeholder>;
  const earlier = s.total - s.commits.length;
  return (
    <div class="branch-summary">
      <p>{branchLine(s)}.</p>
      <h3>Commits</h3>
      <ol class="branch-summary-list">
        {s.commits.map((c) => (
          <li key={c.id}>
            <span>
              <code>{shortId(c.id)}</code> {visible(c.subject)}
            </span>
            <span class="muted">{byline(c)}</span>
          </li>
        ))}
      </ol>
      {earlier > 0 && <p class="muted">and {plural(earlier, "earlier commit")}</p>}
      <h3>Files</h3>
      <dl class="facts">
        {s.files.map((f) => (
          <Fragment key={f.path}>
            <dt>{visible(f.path)}</dt>
            <dd>{fileStatText(f)}</dd>
          </Fragment>
        ))}
      </dl>
      {s.filesCut && <p class="muted">The first {s.files.length} files are listed.</p>}
      <h3>Checks</h3>
      <p>{checks ? mergeChecksText(checks, s.commit) : "..."}</p>
      <div class="actions">
        {p.links.map((l) => (
          <Button key={l.label} onClick={l.run}>
            {l.label}
          </Button>
        ))}
      </div>
    </div>
  );
}
