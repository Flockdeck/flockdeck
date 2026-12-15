// Two branches side by side: the commits each has that the other does not,
// each opening the commit.
import type { CommitInfo } from "../../../proto/ts/proto.ts";
import { Button, Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { useLoad } from "../app/load.ts";
import { useOpen } from "../app/open.ts";
import { plural, visible } from "../app/text.ts";
import { BranchPick } from "../gitlog/BranchPick.tsx";
import { byline, mergeMark, shortId } from "../gitlog/model.ts";
import { refLabel } from "./model.ts";
import { ReadFailed } from "../app/ReadFailed.tsx";

type CompareBranches = Extract<Tab, { kind: "compareBranches" }>;

export function CompareBranchesTab({ tab }: { tab: CompareBranches }) {
  const app = useApp();
  const open = useOpen();
  const { projectId } = useAppPick("projectId");
  const res = useLoad(
    async () => (tab.a && tab.b ? app.transport.call("vcs.compareBranches", { projectId: projectId!, checkout: tab.checkout, a: tab.a, b: tab.b }) : undefined),
    [projectId, tab.checkout, tab.a, tab.b],
    // A branch moves with a commit, a fetch or a pull in any of the project's checkouts.
    { follow: (again) => [app.transport.on("vcs.changed", (e) => e.projectId === projectId && again())] },
  );
  const side = (title: string, commits: CommitInfo[], more: boolean | undefined, none: string) => (
    <section class="compare-side" aria-label={title}>
      <b>
        {title} ({more ? `${commits.length}+` : commits.length})
      </b>
      {commits.length === 0 && <Placeholder>{none}</Placeholder>}
      <div class="diff-rows" role="list">
        {commits.map((c) => (
          <div role="listitem" class="change" key={c.id}>
            <div class="grow change-names">
              <button type="button" class="change-path" title={visible(c.subject)} onClick={() => open({ kind: "commit", checkout: tab.checkout, commit: c.id })}>
                {visible(c.subject)}
              </button>
              <span class="list-line">
                {mergeMark(c)}
                {byline(c)} · <span title={c.id}>{shortId(c.id)}</span>
              </span>
            </div>
          </div>
        ))}
      </div>
      {more && <Placeholder>Only the newest {plural(commits.length, "commit")} are listed.</Placeholder>}
    </section>
  );
  const body = () => {
    if (!tab.a || !tab.b) return <Placeholder>Pick two branches to compare.</Placeholder>;
    if (res.error) return <ReadFailed load={res} title="Cannot compare the branches" />;
    if (!res.value) return <Loading text="Comparing..." load={res} />;
    const [a, b] = [refLabel(tab.a), refLabel(tab.b)];
    const v = res.value;
    if (v.onlyA.length === 0 && v.onlyB.length === 0) return <Placeholder>{`${a} and ${b} hold the same commits.`}</Placeholder>;
    return (
      <>
        {side(`In ${b}, not in ${a}`, v.onlyB, v.moreB, `${a} has every commit of ${b}.`)}
        {side(`In ${a}, not in ${b}`, v.onlyA, v.moreA, `${b} has every commit of ${a}.`)}
      </>
    );
  };
  const pick = (a: string | undefined, b: string | undefined) => open({ kind: "compareBranches", checkout: tab.checkout, ...(a && { a }), ...(b && { b }) });
  return (
    <div class="diff">
      <div class="compare-picks">
        <BranchPick label="Compare" value={tab.a ?? ""} first="Pick a branch" focus={!tab.a} onPick={(a) => pick(a || undefined, tab.b)} />
        <BranchPick label="with" value={tab.b ?? ""} first="Pick a branch" focus={!!tab.a && !tab.b} onPick={(b) => pick(tab.a, b || undefined)} />
        {/* Which branch is on which side, turned round without picking both again. */}
        <Button small variant="link" disabledReason={tab.a && tab.b ? undefined : "Pick two branches first"} onClick={() => pick(tab.b, tab.a)}>
          Swap
        </Button>
      </div>
      {body()}
    </div>
  );
}
