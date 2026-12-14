// The phone's Providers, for an Owner: the servers sessions can run on, each
// opened to test, download its model, edit or remove it, one added from a
// preset, and the project's default. The same calls as the desk's settings.
import { useState } from "preact/hooks";
import type { Provider } from "../../../../proto/ts/proto.ts";
import { Button, Dialog, ErrorText } from "../../controls/index.ts";
import { useAction } from "../../app/action.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { OwnerButton } from "../../app/owner.tsx";
import { isAnthropic } from "../../providers/model.ts";
import { providerLine } from "../../providers/setup.ts";
import { AddProvider, DownloadButton, askRemove, useProviderTests, whyNoProviders } from "../../providers/ProviderActions.tsx";
import { ProviderDialog } from "../../providers/ProviderForm.tsx";
import { ProjectProviderSelect } from "../../providers/ProjectProvider.tsx";
import { ProviderStatusLine } from "../../providers/ProviderStatusLine.tsx";
import { useProviderList } from "../../providers/state.ts";

/** Nothing on a Watch device, which cannot list or change providers. */
export function Providers() {
  const app = useApp();
  useAppPick("conn", "projects", "projectId");
  const list = useProviderList();
  const tests = useProviderTests();
  const saving = useAction();
  const [picked, setPicked] = useState<string>();
  const [editing, setEditing] = useState<Provider>();
  if (app.watchOnly) return null;
  const cannot = whyNoProviders(app);
  const providers = list.value?.providers ?? [];
  const open = providers.find((x) => x.id === picked);
  // One dialog at a time: an action that opens its own closes the provider's.
  const then = (go: () => void) => () => (setPicked(undefined), go());

  return (
    <>
      <h2 class="phone-section">Providers</h2>
      {cannot ? (
        <p class="more-pad muted">{cannot}</p>
      ) : (
        <>
          {providers.map((x) =>
            isAnthropic(x.id) ? (
              <div key={x.id} class="phone-row">
                <span class="phone-row-text">
                  <b>{x.name}</b>
                  <span class="muted">Claude Code as it is set up on {app.machine}</span>
                </span>
              </div>
            ) : (
              <div key={x.id}>
                <button type="button" class="phone-row" onClick={() => setPicked(x.id)}>
                  <span class="phone-row-text">
                    <b>{x.name}</b>
                    <span class="muted">{providerLine(x)}</span>
                  </span>
                  <span aria-hidden="true">›</span>
                </button>
                {/* Outside the button, so the status is announced as it changes. */}
                <div class="more-pad">
                  <ProviderStatusLine provider={x} />
                </div>
              </div>
            ),
          )}
          <div class="more-pad">
            <AddProvider presets={list.value?.presets ?? []} onAdd={setEditing} />
            {app.project && (
              <ProjectProviderSelect project={app.project} providers={providers} save={(call) => void saving.run(call)} addHint="Add a local model or another service above." />
            )}
            {saving.error && <ErrorText>{saving.error}</ErrorText>}
            {list.error && <ErrorText>{list.error}</ErrorText>}
          </div>
        </>
      )}

      {open && (
        <Dialog key="provider" title={open.name} onCancel={() => setPicked(undefined)} actions={<Button onClick={() => setPicked(undefined)}>Close</Button>}>
          <p class="muted">{providerLine(open)}</p>
          <ProviderStatusLine provider={open} />
          {tests.tested[open.id] && <p role="status">{tests.tested[open.id]}</p>}
          <div class="more-actions">
            <OwnerButton busyLabel={tests.busy === open.id ? "Testing..." : undefined} onClick={() => void tests.test(open)} label={`Test ${open.name}`}>
              Test
            </OwnerButton>
            <DownloadButton provider={open} />
            <OwnerButton onClick={then(() => setEditing(open))} label={`Edit ${open.name}`}>
              Edit
            </OwnerButton>
            <OwnerButton variant="danger" onClick={then(() => askRemove(app, list, open))} label={`Remove ${open.name}`}>
              Remove...
            </OwnerButton>
          </div>
        </Dialog>
      )}
      {editing && (
        <ProviderDialog
          start={editing}
          done={(l) => {
            if (l) list.set(l);
            setEditing(undefined);
          }}
        />
      )}
    </>
  );
}
