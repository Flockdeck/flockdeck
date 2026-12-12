// Check this computer: the host's report on the computer it runs on, as
// flockdeck doctor prints it.
import { useState } from "preact/hooks";
import type { DoctorReport, DoctorStatus } from "../../../proto/ts/proto.ts";
import { ErrorText } from "../controls/index.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { useAction } from "../app/action.ts";

const said: Record<DoctorStatus, string> = { ok: "OK", warn: "Warning", fail: "Problem" };

export function CheckComputer() {
  const app = useApp();
  useAppPick("conn");
  const [report, setReport] = useState<DoctorReport>();
  const checking = useAction();
  if (app.watchOnly) return null;
  const check = () => void checking.run(async () => setReport(await app.transport.call("host.doctor", {})));
  return (
    <>
      <h3>This computer</h3>
      <p class="muted">Checks Claude Code, git, the host, start at sign-in, the relay, disk space, updates, and each project's folder and language servers on {app.machine}.</p>
      <div>
        <OwnerButton busyLabel={checking.busy && "Checking..."} onClick={check}>
          {report ? "Check again" : "Check this computer"}
        </OwnerButton>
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
