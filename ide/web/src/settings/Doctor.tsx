// Check this machine: the host's report on the computer it runs on, as
// flockdeck doctor prints it.
import { useState } from "preact/hooks";
import type { DoctorReport, DoctorStatus } from "../../../proto/ts/proto.ts";
import { Button, ErrorText, Status } from "../controls/index.ts";
import { copy } from "../app/bits.tsx";
import { useApp, useAppPick } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { useAction } from "../app/action.ts";

const said: Record<DoctorStatus, string> = { ok: "OK", warn: "Warning", fail: "Problem" };

/**
 * The report as text to paste into a bug report: the version line, then each
 * check. The host has hidden its secrets already.
 */
export function reportText(report: DoctorReport, version: string | undefined): string {
  const checks = report.checks.map((c) => `${said[c.status]}: ${c.name}: ${c.detail}${c.fix ? `. ${c.fix}` : ""}`);
  return [...(version ? [version] : []), ...checks].join("\n");
}

/** version: the Flockdeck version and system, first in a copied report. */
export function CheckComputer({ version }: { version?: string }) {
  const app = useApp();
  useAppPick("conn");
  const [report, setReport] = useState<DoctorReport>();
  const [copied, setCopied] = useState<string>();
  const checking = useAction();
  if (app.watchOnly) return null;
  const check = () => void checking.run(async () => setReport(await app.transport.call("host.doctor", {})));
  return (
    <>
      <h3>Check this machine</h3>
      <p class="muted">Checks Claude Code, git, the host, start at sign-in, the relay, disk space, updates, and each project's folder and language servers on {app.machine}.</p>
      <div>
        <OwnerButton busyLabel={checking.busy && "Checking..."} onClick={check}>
          {report ? "Check again" : "Check"}
        </OwnerButton>
        {report && (
          <Button onClick={() => void copy(reportText(report, version)).then((ok) => setCopied(ok ? "Copied. It names folders on this machine, so look it over before you share it." : "The browser did not allow copying."))}>
            Copy report
          </Button>
        )}
        <Status as="span" class="muted" text={copied} />
      </div>
      {checking.error && <ErrorText as="p">{checking.error}</ErrorText>}
      {report && (
        <ul class="doctor" aria-label={`Checks of ${app.machine}`}>
          {report.checks.map((c, i) => (
            <li key={i} class={`doctor-${c.status}`}>
              <span class="doctor-status">{said[c.status]}</span>
              <span>
                <b>{c.name}</b>: {c.detail}
                {c.fix && <span class="doctor-fix">{c.fix}</span>}
              </span>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
