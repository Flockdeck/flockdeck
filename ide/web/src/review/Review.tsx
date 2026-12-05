// Review of a checkout's branch: its checks and the merge gate (d-review,
// x-checks-trust).
import { useEffect, useState } from "preact/hooks";
import type { CheckOutput, ChecksState } from "../../../proto/ts/proto.ts";
import { Button, Placeholder } from "../controls/index.ts";
import { Loading } from "../app/bits.tsx";
import { useApp, useAppState } from "../app/ctx.ts";
import { MergeCard } from "./merge/MergeCard.tsx";
import { runOf, status } from "./model.ts";
import "./review.css";

export function Review({ checkout }: { checkout: string }) {
  const app = useApp();
  const { projectId, conn, status: git } = useAppState();
  const [checks, setChecks] = useState<ChecksState>();
  const [shown, setShown] = useState<{ name: string; output: CheckOutput }>();
  const [error, setError] = useState<string>();
  const why = app.readOnly ? "Not available while read only" : undefined;
  const at = { projectId: projectId!, checkout };

  const read = async () => {
    try {
      setChecks(await app.transport.call("checks.get", at));
      setError(undefined);
    } catch (e) {
      setError((e as Error).message);
    }
  };
  useEffect(() => {
    if (conn.status !== "connected") return;
    void read();
    return app.transport.on("check.changed", (r) => r.projectId === projectId && void read());
    // git status is read again after a commit, which makes earlier results old.
  }, [projectId, conn.status, git]);

  if (!checks) return error ? <div class="page field-error">{error}</div> : <Loading text="Loading checks..." />;

  const run = async () => {
    setError(undefined);
    try {
      await app.transport.call("checks.run", at);
    } catch (e) {
      setError((e as Error).message);
    }
    await read();
  };

  const allow = () =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Run these checks for ${app.project?.name}?`,
        text: `The file .flockdeck/checks.json in this project lists:\n${checks.checks.map((c) => c.command).join("\n")}\nThey run on ${app.machine} with your permissions.`,
        action: "Allow and run",
        busy: "Starting...",
        run: async () => {
          await app.transport.call("checks.allow", { ...at, hash: checks.hash! });
          await run();
        },
      },
    });

  const open = async (name: string, logFile: string) => {
    try {
      setShown({ name, output: await app.transport.call("checks.output", { projectId: projectId!, logFile }) });
    } catch (e) {
      setError((e as Error).message);
    }
  };

  const running = checks.runs.some((r) => r.running);
  return (
    <div class="review">
      <div class="page review-checks">
      <h2 class="page-title">Checks</h2>
      <span class="muted">On commit {checks.commit.slice(0, 7)}</span>
      {checks.problem && <div class="field-error">{checks.problem}</div>}
      {!checks.problem && checks.checks.length === 0 && <Placeholder>No checks for this project</Placeholder>}
      {checks.checks.map((c) => {
        const r = runOf(checks, c.name);
        const s = status(r);
        return (
          <div class="check-row" key={c.name}>
            <span class={`check-dot is-${s.replace(" ", "-")}`} aria-hidden="true" />
            <span class="grow">
              <b>{c.name}</b>, {s}
              <div class="muted check-command">{c.command}</div>
            </span>
            {r && !r.running && (
              <Button small variant="link" onClick={() => void open(c.name, r.logFile)}>
                Output
              </Button>
            )}
          </div>
        );
      })}
      {checks.checks.length > 0 && (
        <div class="actions">
          <Button
            disabledReason={why ?? (running ? "Running" : checks.dirty ? "Commit the changes first: a result counts for a commit" : undefined)}
            onClick={() => (checks.allowed ? void run() : allow())}
          >
            Run checks
          </Button>
          {checks.dirty && <span class="muted">There are uncommitted changes.</span>}
        </div>
      )}
      {error && (
        <div class="field-error" role="alert">
          {error}
        </div>
      )}
      {shown && (
        <>
          <b>Output of {shown.name}</b>
          {shown.output.truncated && <span class="muted">Only the end is shown.</span>}
          <pre class="output">{shown.output.text || "No output."}</pre>
        </>
      )}
      </div>
      <div class="page review-merge">
        <MergeCard checkout={checkout} withDiff />
      </div>
    </div>
  );
}
