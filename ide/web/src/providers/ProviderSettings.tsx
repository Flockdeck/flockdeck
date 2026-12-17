// Providers: the servers sessions can run on besides Anthropic, with a form
// that adds one from a preset or changes one, and a test of each.
import { useState } from "preact/hooks";
import type { Provider } from "../../../proto/ts/proto.ts";
import { ErrorText, Placeholder, Status } from "../controls/index.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { OwnerButton } from "../app/owner.tsx";
import { isAnthropic } from "./model.ts";
import { providerLine } from "./setup.ts";
import { AddProvider, DownloadButton, askRemove, useProviderTests, whyNoProviders } from "./ProviderActions.tsx";
import { ProviderDialog } from "./ProviderForm.tsx";
import { ProviderStatusLine } from "./ProviderStatusLine.tsx";
import { useProviderList } from "./state.ts";

export function ProviderSettings() {
  const app = useApp();
  useAppPick("conn");
  const list = useProviderList();
  const [editing, setEditing] = useState<Provider>();
  const tests = useProviderTests();
  const cannot = whyNoProviders(app);
  if (cannot) return <Placeholder>{cannot}</Placeholder>;
  const providers = list.value?.providers ?? [];

  return (
    <div class="settings-stack">
      <p class="muted">Sessions run on Anthropic unless a session, its role or its project names another provider.</p>
      <table class="table">
        <thead>
          <tr>
            <th>Provider</th>
            <th>Runs</th>
            <th>Status</th>
            <th>
              <span class="sr">Actions</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {providers.map((x) => (
            <tr key={x.id}>
              <td>{x.name}</td>
              <td>{isAnthropic(x.id) ? "Claude Code as it is set up on " + app.machine : providerLine(x)}</td>
              <td>
                <ProviderStatusLine provider={x} />
                {/* Read out as it comes: the focus stays on Test, a cell away. */}
                <Status as="span" text={tests.tested[x.id]} />
              </td>
              <td class="table-actions">
                {!isAnthropic(x.id) && (
                  <>
                    <OwnerButton small busyLabel={tests.busy === x.id ? "Testing..." : undefined} onClick={() => void tests.test(x)} label={`Test ${x.name}`}>
                      Test
                    </OwnerButton>
                    <DownloadButton provider={x} />
                    <OwnerButton small onClick={() => setEditing(x)} label={`Edit ${x.name}`}>
                      Edit
                    </OwnerButton>
                    <OwnerButton small variant="danger" onClick={() => askRemove(app, list, x)} label={`Remove ${x.name}`}>
                      Remove...
                    </OwnerButton>
                  </>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <AddProvider presets={list.value?.presets ?? []} onAdd={setEditing} />
      {list.error && <ErrorText>{list.error}</ErrorText>}
      {editing && (
        <ProviderDialog
          start={editing}
          done={(l) => {
            if (l) list.set(l);
            setEditing(undefined);
          }}
        />
      )}
    </div>
  );
}
