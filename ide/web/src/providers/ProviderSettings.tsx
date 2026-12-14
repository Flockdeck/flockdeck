// Providers: the servers sessions can run on besides Anthropic, with a form
// that adds one from a preset or changes one, and a test of each.
import { useState } from "preact/hooks";
import type { Provider, ProviderList, ProviderPreset } from "../../../proto/ts/proto.ts";
import { Button, Dialog, ErrorText, Input, Placeholder, Select, TextArea } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { whyHostCannot } from "../app/hostcaps.ts";
import { OwnerButton } from "../app/owner.tsx";
import { ownerOnly } from "../devices/model.ts";
import { ModelField } from "./ModelField.tsx";
import { envText, isAnthropic, kindNames, needsDownload, parseEnv, providerLine } from "./model.ts";
import { ProviderStatusLine } from "./ProviderStatusLine.tsx";
import { useProviderList, useProviderStatus } from "./state.ts";

const cacheTypes = ["q8_0", "f16", "q4_0"].map((t) => ({ value: t, label: t }));

/** A whole number typed in a text field, or undefined for one that is not. */
const whole = (text: string) => (/^\d+$/.test(text.trim()) ? Number(text.trim()) : undefined);

function ProviderDialog(p: { start: Provider; done: (list?: ProviderList) => void }) {
  const app = useApp();
  const [v, setV] = useState(p.start);
  const [token, setToken] = useState("");
  const [clearToken, setClearToken] = useState(false);
  const [env, setEnv] = useState(envText(p.start.env));
  const [numbers, setNumbers] = useState({
    contextLength: String(p.start.contextLength ?? ""),
    parallel: String(p.start.parallel ?? ""),
    port: String(p.start.port ?? ""),
  });
  const saving = useAction();
  const set = (patch: Partial<Provider>) => setV((x) => ({ ...x, ...patch }));
  const ollama = v.kind === "ollama";
  const parsed = parseEnv(env);
  const badNumber = ollama && Object.values(numbers).some((n) => whole(n) === undefined) ? "Context length, parallel requests and port are whole numbers" : undefined;
  const why = saving.busy
    ? "Saving..."
    : !v.name.trim()
      ? "Name the provider"
      : !v.model?.trim()
        ? "Name the model"
        : !ollama && !v.baseUrl?.trim()
          ? "Give the server's address"
          : "error" in parsed
            ? parsed.error
            : badNumber;
  const save = () =>
    saving.run(async () => {
      if ("error" in parsed) return;
      const provider: Provider = {
        ...v,
        env: parsed.env,
        ...(ollama ? { contextLength: whole(numbers.contextLength), parallel: whole(numbers.parallel), port: whole(numbers.port) } : {}),
      };
      p.done(await app.transport.call("providers.set", { provider, token: token || undefined, clearToken: clearToken || undefined }));
    });
  return (
    <Dialog
      title={p.start.id ? `Edit ${p.start.name}` : `Add ${kindNames[v.kind]}`}
      onCancel={() => p.done()}
      wide
      actions={
        <>
          <Button variant="primary" disabledReason={why} onClick={() => void save()}>
            {saving.busy ? "Saving..." : "Save"}
          </Button>
          <Button onClick={() => p.done()}>Cancel</Button>
        </>
      }
    >
      <Input label="Name" value={v.name} onInput={(name) => set({ name })} />
      {!ollama && <Input label="Address" value={v.baseUrl ?? ""} onInput={(baseUrl) => set({ baseUrl })} hint="Without /v1, such as http://127.0.0.1:8080. Claude Code adds the rest." />}
      <ModelField providerId={p.start.id || undefined} value={v.model ?? ""} onInput={(model) => set({ model })} hint="The model id the server knows, such as qwen3-coder." />
      {!ollama && (
        <>
          <Input
            label="Token"
            secret
            value={token}
            onInput={(t) => (setToken(t), setClearToken(false))}
            hint={p.start.hasToken ? "A token is kept. Leave this empty to keep it." : "Optional. Sent to the server as a bearer token."}
          />
          {p.start.hasToken && !token && (
            <Button small variant="link" pressed={clearToken} onClick={() => setClearToken(!clearToken)}>
              {clearToken ? "The token will be removed" : "Remove the kept token"}
            </Button>
          )}
          <Input label="Models address" value={v.modelsUrl ?? ""} onInput={(modelsUrl) => set({ modelsUrl })} hint="Optional. Where the server lists its models, when not at /v1/models." />
        </>
      )}
      {ollama && (
        <>
          <Input label="Context length" value={numbers.contextLength} onInput={(contextLength) => setNumbers((n) => ({ ...n, contextLength }))} hint="Tokens. Claude Code needs about 64k." />
          <Select label="KV cache type" value={v.kvCacheType ?? "q8_0"} options={cacheTypes} onInput={(kvCacheType) => set({ kvCacheType })} />
          <Input label="Parallel requests" value={numbers.parallel} onInput={(parallel) => setNumbers((n) => ({ ...n, parallel }))} hint="Each one holds its own cache in GPU memory." />
          <Input label="Stop the server after" value={v.idleTimeout ?? ""} onInput={(idleTimeout) => set({ idleTimeout })} hint="Idle time after the last session, such as 10m." />
          <Input label="Port" value={numbers.port} onInput={(port) => setNumbers((n) => ({ ...n, port }))} hint="Flockdeck's own Ollama server, apart from the Ollama app's." />
        </>
      )}
      <TextArea label="Other variables" value={env} onInput={setEnv} rows={3} hint="One NAME=value a line, added to Claude Code's environment." error={"error" in parsed ? parsed.error : undefined} />
      <span class="muted">Stored on {app.machine}. The token is not shown again.</span>
      {saving.error && <ErrorText>{saving.error}</ErrorText>}
    </Dialog>
  );
}

/**
 * Downloads an Ollama provider's model, only when clicked: a model is many
 * gigabytes. The status line shows the download as it goes.
 */
function DownloadButton(p: { provider: Provider }) {
  const app = useApp();
  const status = useProviderStatus(p.provider);
  const pulling = useAction();
  if (p.provider.kind !== "ollama") return null;
  const st = status.value;
  const downloading = st?.state === "downloading";
  const busy = pulling.busy || downloading;
  return (
    <>
      <OwnerButton
        small
        variant={needsDownload(st) ? "primary" : undefined}
        busyLabel={busy ? "Downloading..." : undefined}
        onClick={() => void pulling.run(() => app.transport.call("providers.pull", { id: p.provider.id }))}
        label={`Download ${p.provider.model} for ${p.provider.name}`}
      >
        Download model
      </OwnerButton>
      {pulling.error && <ErrorText>{pulling.error}</ErrorText>}
    </>
  );
}

/** A preset as the form starts with it. */
const fromPreset = (preset: ProviderPreset): Provider => ({ ...preset.provider, id: "" });

export function ProviderSettings() {
  const app = useApp();
  useAppPick("conn");
  const list = useProviderList();
  const [editing, setEditing] = useState<Provider>();
  const [preset, setPreset] = useState("");
  const [tested, setTested] = useState<Record<string, string>>({});
  const testing = useAction<string>();
  if (app.watchOnly) return <Placeholder>{ownerOnly}.</Placeholder>;
  const cannot = whyHostCannot(app, "providers");
  if (cannot) return <Placeholder>{cannot}</Placeholder>;
  const providers = list.value?.providers ?? [];
  const presets = list.value?.presets ?? [];

  const test = (x: Provider) =>
    testing.run(async () => {
      setTested((t) => ({ ...t, [x.id]: "" }));
      try {
        await app.transport.call("providers.test", { id: x.id });
        setTested((t) => ({ ...t, [x.id]: "Reachable" }));
      } catch (e) {
        setTested((t) => ({ ...t, [x.id]: (e as Error).message }));
      }
    }, x.id);

  const remove = (x: Provider) =>
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Remove ${x.name}?`,
        text: "Sessions running on it keep running.",
        action: "Remove",
        busy: "Removing...",
        danger: true,
        run: async () => list.set(await app.transport.call("providers.remove", { id: x.id })),
      },
    });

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
                {tested[x.id] ?? ""}
              </td>
              <td class="table-actions">
                {!isAnthropic(x.id) && (
                  <>
                    <OwnerButton small busyLabel={testing.busy === x.id ? "Testing..." : undefined} onClick={() => void test(x)} label={`Test ${x.name}`}>
                      Test
                    </OwnerButton>
                    <DownloadButton provider={x} />
                    <OwnerButton small onClick={() => setEditing(x)} label={`Edit ${x.name}`}>
                      Edit
                    </OwnerButton>
                    <OwnerButton small variant="danger" onClick={() => remove(x)} label={`Remove ${x.name}`}>
                      Remove...
                    </OwnerButton>
                  </>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <div class="actions">
        <Select label="Add" value={preset} options={[{ value: "", label: "Choose a kind" }, ...presets.map((x) => ({ value: x.id, label: x.name }))]} onInput={setPreset} />
        <OwnerButton
          disabledReason={preset ? undefined : "Choose a kind of provider"}
          onClick={() => {
            const found = presets.find((x) => x.id === preset);
            if (found) setEditing(fromPreset(found));
          }}
        >
          Add provider...
        </OwnerButton>
      </div>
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
