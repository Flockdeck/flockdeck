// Staging a changed file's hunks on the phone, as the desk's diff does: its
// changes not staged, each hunk with Stage, and those staged, each with
// Unstage. Commit then takes the staged parts (vcs.commit's staged).
import { useEffect, useState } from "preact/hooks";
import type { Change, DiffResult, HunkAction } from "../../../../proto/ts/proto.ts";
import { useApp } from "../../app/ctx.ts";
import { Button } from "../../controls/Button.tsx";
import { hunkActions, type DiffSide } from "../../changes/diff.ts";
import { plural } from "../../app/text.ts";
import { diffLines } from "./diffLines.ts";
import { errorText, failKind, type FailKind } from "../../app/errors.ts";
import { ReadFailed } from "../../app/ReadFailed.tsx";

type Lines = ReturnType<typeof diffLines>;

/** A diff's lines in hunks, each from its heading. */
export function hunksOf(lines: Lines): Lines[] {
  const hunks: Lines[] = [];
  for (const l of lines) {
    if (l.sign === "@") hunks.push([l]);
    else hunks.at(-1)?.push(l);
  }
  return hunks;
}

const sides: { side: DiffSide; title: string; action: (c: Change) => HunkAction | undefined; label: string; done: string }[] = [
  { side: "unstaged", title: "Not staged", action: (c) => (hunkActions(c, "unstaged").includes("stage") ? "stage" : undefined), label: "Stage", done: "Staged the hunk." },
  { side: "staged", title: "Staged", action: (c) => (hunkActions(c, "staged").includes("unstage") ? "unstage" : undefined), label: "Unstage", done: "Unstaged the hunk." },
];

export function Hunks(p: { change: Change; checkout: string }) {
  const app = useApp();
  const projectId = app.state.projectId!;
  const [read, setRead] = useState<Partial<Record<DiffSide, DiffResult>>>({});
  const [tick, setTick] = useState(0);
  // A failed read is said, with Try again, rather than shown as a file with no hunks.
  const [failed, setFailed] = useState<{ error: string; failed: FailKind }>();
  const mark = `${p.change.index}${p.change.worktree}`;
  useEffect(() => {
    let current = true;
    void (async () => {
      try {
        const all = await Promise.all(
          sides.map(async ({ side }) => [side, await app.transport.call("vcs.diff", { projectId, checkout: p.checkout, path: p.change.path, staged: side === "staged", unstaged: side === "unstaged" })] as const),
        );
        if (current) (setRead(Object.fromEntries(all)), setFailed(undefined));
      } catch (e) {
        if (current) setFailed({ error: errorText(e, app.machine), failed: failKind(e) });
      }
    })();
    return () => void (current = false);
  }, [p.change.path, p.checkout, mark, tick]);

  const act = (side: DiffSide, action: HunkAction, hunk: number, done: string) =>
    void app.attempt(async () => {
      await app.transport.call("vcs.hunk", { projectId, checkout: p.checkout, path: p.change.path, action, hunk, version: read[side]?.version ?? "" });
      await app.refreshStatus();
      app.say(done);
      setTick((n) => n + 1);
    });

  if (failed) return <ReadFailed load={{ ...failed, again: async () => setTick((n) => n + 1) }} />;
  return (
    <div class="phone-hunks">
      {sides.map(({ side, title, action, label, done }) => {
        const verb = action(p.change);
        const hunks = hunksOf(diffLines(read[side]?.diff ?? ""));
        if (!verb || hunks.length === 0) return null;
        return (
          <section key={side} aria-label={title}>
            <h3>
              {title}: {plural(hunks.length, "hunk")}
            </h3>
            {hunks.map((h, i) => (
              <div key={i} class="phone-hunk">
                <pre class="phone-diff">
                  {h.map((l, j) => (
                    <div key={j} class={l.sign === "+" ? "is-added" : l.sign === "−" ? "is-removed" : l.sign === "@" ? "muted" : undefined}>
                      {l.sign === "@" ? l.text : `${l.sign} ${l.text}`}
                    </div>
                  ))}
                </pre>
                <Button small disabledReason={app.whyReadOnly} onClick={() => act(side, verb, i, done)}>
                  {label}
                </Button>
              </div>
            ))}
          </section>
        );
      })}
    </div>
  );
}
