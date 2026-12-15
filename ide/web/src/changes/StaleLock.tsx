// A repository a killed git left locked: every git action that writes the
// index fails until its index.lock goes. The host tells it only when no git
// runs on the computer, so removing it here is safe.
import { useAction } from "../app/action.ts";
import { useApp } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { Banner, ErrorText } from "../controls/index.ts";

export const staleLockText =
  "A git command that stopped part way left this repository locked, so commits and other git actions fail. No git is running now, so the lock can be removed safely.";

export function StaleLock({ base }: { base: { projectId: string; checkout: string } }) {
  const app = useApp();
  const action = useAction();
  const unlock = () =>
    action.run(async () => {
      await app.transport.call("vcs.unlock", base);
      await app.refreshStatus();
      app.say("The repository is unlocked.");
    });
  return (
    <Banner tone="warning" title="The repository is locked">
      <span class="grow">{staleLockText}</span>
      <OwnerButton small busyLabel={action.busy ? "Unlocking..." : undefined} onClick={() => void unlock()}>
        Unlock
      </OwnerButton>
      {action.error && <ErrorText as="span">{action.error}</ErrorText>}
    </Banner>
  );
}
