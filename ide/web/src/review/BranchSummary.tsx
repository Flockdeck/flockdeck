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
import type { BranchSummary } from "../../../proto/ts/proto.ts";
import "./review.css";

export type SummaryLink = { label: string; run: () => void };

/**
 * level is that of its section headings: one below the page's title. With
 * showFile, each file's name opens its diff in the review of the branch.
 */
export function BranchSummaryView(p: { projectId: string; checkout: string; links: SummaryLink[]; level: 2 | 3; showFile?: ((path: string) => void) | undefined }) {
  const H = p.level === 2 ? "h2" : "h3";
  const { value: s, error } = useBranchSummary(p.checkout, { project: p.projectId });
  const checks = useChecks(p.checkout, { project: p.projectId }).value;
  if (!s) return error ? <ErrorText>{error}</ErrorText> : <Loading text="Reading the branch..." />;
  if (s.total === 0) return <Placeholder>{branchLine(s)}.</Placeholder>;
  return (
    <div class="branch-summary">
      <p>{branchLine(s)}.</p>
      <H>Commits</H>
      <CommitList summary={s} />
      <H>Files</H>
      <dl class="facts">
        {s.files.map((f) => (
          <Fragment key={f.path}>
            <dt>
              {p.showFile ? (
                <Button small variant="link" label={`Show the diff of ${visible(f.path)}`} onClick={() => p.showFile!(f.path)}>
                  {visible(f.path)}
                </Button>
              ) : (
                visible(f.path)
              )}
            </dt>
            <dd>{fileStatText(f)}</dd>
          </Fragment>
        ))}
      </dl>
      {s.filesCut && <p class="muted">The first {s.files.length} files are listed.</p>}
      <H>Checks</H>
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

/** The branch's newest commits, newest first, and how many earlier ones there are. */
export function CommitList({ summary: s }: { summary: Pick<BranchSummary, "total" | "commits"> }) {
  const earlier = s.total - s.commits.length;
  return (
    <>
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
    </>
  );
}
