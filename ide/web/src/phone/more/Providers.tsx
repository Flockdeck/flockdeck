// The phone's Providers, for an Owner: the servers sessions can run on, each
// opened to test, download its model, edit or remove it, one added from a
// preset. The same calls as the desk's settings. What the project runs on is
// in its own section, RunsOn.
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import type { Provider } from "../../../../proto/ts/proto.ts";
import { Button, Dialog, ErrorText, Status } from "../../controls/index.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { OwnerButton } from "../../app/owner.tsx";
import { isAnthropic } from "../../providers/model.ts";
import { providerLine } from "../../providers/setup.ts";
import { AddProvider, DownloadButton, askRemove, useProviderTests, whyNoProviders } from "../../providers/ProviderActions.tsx";
import { ProviderDialog } from "../../providers/ProviderForm.tsx";
import { ProviderStatusLine } from "../../providers/ProviderStatusLine.tsx";
import { useProviderList } from "../../providers/state.ts";
import { PhoneNav } from "../app/navContext.ts";

/** Nothing on a Watch device, which cannot list or change providers. */
export function Providers() {
  const app = useApp();
  useAppPick("conn", "projects", "projectId");
  const list = useProviderList();
  const tests = useProviderTests();
  const [picked, setPicked] = useState<string>();
  const [editing, setEditing] = useState<Provider>();
  const cannot = whyNoProviders(app);
  // Sent here to add a provider, as a limit's notice does: the field takes the focus.
  const nav = useContext(PhoneNav);
  const add = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const field = add.current?.querySelector<HTMLElement>("select");
    if (nav?.get().moreSeek !== "addProvider" || !field) return;
    nav.set({ moreSeek: undefined });
    field.focus();
    field.scrollIntoView?.({ block: "center" });
  }, [!!cannot, app.watchOnly]);
  if (app.watchOnly) return null;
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
          <div class="more-pad" ref={add}>
            <AddProvider presets={list.value?.presets ?? []} onAdd={setEditing} />
            {list.error && <ErrorText>{list.error}</ErrorText>}
          </div>
        </>
      )}

      {open && (
        <Dialog key="provider" title={open.name} onCancel={() => setPicked(undefined)} actions={<Button onClick={() => setPicked(undefined)}>Close</Button>}>
          <p class="muted">{providerLine(open)}</p>
          <ProviderStatusLine provider={open} />
          <Status text={tests.tested[open.id]} />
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
