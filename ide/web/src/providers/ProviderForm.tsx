// The form that adds a provider from a preset or changes one. The token is
// typed but never shown back.
import { useState } from "preact/hooks";
import type { Provider, ProviderKind, ProviderList } from "../../../proto/ts/proto.ts";
import { Button, Dialog, ErrorText, Input, Select, Switch, TextArea } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import { useApp } from "../app/ctx.ts";
import { ModelField } from "./ModelField.tsx";
import { envText, kindNames, parseEnv, sameServer } from "./setup.ts";

const cacheTypes = ["q8_0", "f16", "q4_0"].map((t) => ({ value: t, label: t }));

const backends = [
  { value: "auto", label: "Auto" },
  { value: "metal", label: "Metal (a Mac's GPU)" },
  { value: "asm", label: "asm (the CPU)" },
];

/** A whole number typed in a text field, or undefined for one that is not. */
const whole = (text: string) => (/^\d+$/.test(text.trim()) ? Number(text.trim()) : undefined);

/** A whole number, or 0 for an empty field, which leaves it to the server. */
const wholeOrNone = (text: string) => (text.trim() ? whole(text) : 0);

/** done gets the list the host returns after a save, or nothing on Cancel. */
export function ProviderDialog(p: { start: Provider; done: (list?: ProviderList) => void }) {
  const app = useApp();
  const [v, setV] = useState(p.start);
  const [token, setToken] = useState("");
  const [clearToken, setClearToken] = useState(false);
  const [env, setEnv] = useState(envText(p.start.env));
  const [numbers, setNumbers] = useState({
    contextLength: String(p.start.contextLength ?? ""),
    parallel: String(p.start.parallel ?? ""),
    port: String(p.start.port ?? ""),
    draftCount: String(p.start.draftCount || ""),
    threads: String(p.start.threads || ""),
  });
  const saving = useAction();
  const set = (patch: Partial<Provider>) => setV((x) => ({ ...x, ...patch }));
  const ollama = v.kind === "ollama";
  const mlx = v.kind === "mlxasm";
  const local = ollama || mlx;
  const parsed = parseEnv(env);
  // The host drops a kept token when the requests would go to another server,
  // or the variables change.
  const kept = p.start.hasToken && sameServer(p.start, { ...v, env: "error" in parsed ? v.env : parsed.env });
  const badNumber =
    ollama && [numbers.contextLength, numbers.parallel, numbers.port].some((n) => whole(n) === undefined)
      ? "Context length, parallel requests and port are whole numbers"
      : mlx && ([numbers.contextLength, numbers.port].some((n) => whole(n) === undefined) || [numbers.draftCount, numbers.threads].some((n) => wholeOrNone(n) === undefined))
        ? "Context length, draft tokens, threads and port are whole numbers"
        : undefined;
  const why = saving.busy
    ? "Saving..."
    : !v.name.trim()
      ? "Name the provider"
      : mlx && !v.modelPath?.trim()
        ? "Give the model file's path"
        : !mlx && !v.model?.trim()
        ? "Name the model"
        : !local && !v.baseUrl?.trim()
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
        ...(mlx ? { contextLength: whole(numbers.contextLength), port: whole(numbers.port), draftCount: wholeOrNone(numbers.draftCount), threads: wholeOrNone(numbers.threads) } : {}),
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
      {!local && <Input label="Address" value={v.baseUrl ?? ""} onInput={(baseUrl) => set({ baseUrl })} hint="Without /v1, such as http://127.0.0.1:8080. Claude Code adds the rest." />}
      {!mlx && (
        <ModelField providerId={p.start.id || undefined} value={v.model ?? ""} onInput={(model) => set({ model })} hint={ollama ? ollamaModelHint : "The model id the server knows, such as qwen3-coder."} />
      )}
      {!local && (
        <>
          <Input
            label="Token"
            secret
            value={token}
            onInput={(t) => (setToken(t), setClearToken(false))}
            hint={
              kept
                ? "A token is kept. Leave this empty to keep it."
                : p.start.hasToken
                  ? "The address or the other variables changed, so the kept token is removed. Enter it again to keep using it."
                  : "Optional. Sent to the server as a bearer token."
            }
          />
          {kept && !token && (
            <Button small variant="link" pressed={clearToken} onClick={() => setClearToken(!clearToken)}>
              {clearToken ? "The token will be removed" : "Remove the kept token"}
            </Button>
          )}
          <Input label="Models address" value={v.modelsUrl ?? ""} onInput={(modelsUrl) => set({ modelsUrl })} hint="Optional. Where the server lists its models, when not at /v1/models." />
        </>
      )}
      {ollama && (
        <>
          <Input label="Context length" value={numbers.contextLength} onInput={(contextLength) => setNumbers((n) => ({ ...n, contextLength }))} hint={contextHint} />
          <Select label="KV cache type" value={v.kvCacheType ?? "q8_0"} options={cacheTypes} onInput={(kvCacheType) => set({ kvCacheType })} hint={cacheHint} />
          <Input label="Parallel requests" value={numbers.parallel} onInput={(parallel) => setNumbers((n) => ({ ...n, parallel }))} hint="Each one holds its own cache in GPU memory." />
          <Input label="Stop the server after" value={v.idleTimeout ?? ""} onInput={(idleTimeout) => set({ idleTimeout })} hint="Idle time after the last session, such as 10m." />
          <Input label="Port" value={numbers.port} onInput={(port) => setNumbers((n) => ({ ...n, port }))} hint="Flockdeck's own Ollama server, apart from the Ollama app's." />
        </>
      )}
      {mlx && (
        <>
          <Input label="mlx-asm program" value={v.program ?? ""} onInput={(program) => set({ program })} hint={programHint} />
          <Input label="Model file" value={v.modelPath ?? ""} onInput={(modelPath) => set({ modelPath })} hint={`The full path of the model's .gguf file on ${app.machine}. For a model in parts, its first part.`} />
          <Input label="Draft model file" value={v.draftPath ?? ""} onInput={(draftPath) => set({ draftPath })} hint={draftHint} />
          {!!v.draftPath?.trim() && <Input label="Draft tokens" value={numbers.draftCount} onInput={(draftCount) => setNumbers((n) => ({ ...n, draftCount }))} hint="How many tokens the draft model guesses at a time. Empty is 7." />}
          <Select label="Backend" value={v.backend || "auto"} options={backends} onInput={(backend) => set({ backend })} hint="Auto is Metal on a Mac and asm elsewhere." />
          <Switch label="4-bit weights" byDefault={false} checked={!!v.q4} onChange={(q4) => set({ q4 })} hint="On a Mac's GPU: about half the memory, and faster." />
          <Input label="Context length" value={numbers.contextLength} onInput={(contextLength) => setNumbers((n) => ({ ...n, contextLength }))} hint={contextHint} />
          <Input label="Threads" value={numbers.threads} onInput={(threads) => setNumbers((n) => ({ ...n, threads }))} hint="CPU threads for the asm backend. Empty lets mlx-asm choose." />
          <Input label="Stop the server after" value={v.idleTimeout ?? ""} onInput={(idleTimeout) => set({ idleTimeout })} hint="Idle time after the last session, such as 10m." />
          <Input label="Port" value={numbers.port} onInput={(port) => setNumbers((n) => ({ ...n, port }))} hint={`The port mlx-asm answers on, on ${app.machine} only.`} />
        </>
      )}
      <TextArea label="Other variables" value={env} onInput={setEnv} rows={3} hint="One NAME=value a line, added to Claude Code's environment." error={"error" in parsed ? parsed.error : undefined} />
      <span class="muted">
        Stored on {app.machine}.{!mlx && " The token is not shown again."} {providerTakesEffect(v.kind)}
      </span>
      {saving.error && <ErrorText>{saving.error}</ErrorText>}
    </Dialog>
  );
}

/** What an Ollama provider's model is: a name from Ollama's library, downloaded once saved. */
/** When a saved change reaches the sessions: those started after it, and a local server once its sessions have ended. */
export const providerTakesEffect = (kind: ProviderKind) =>
  `Sessions started after you save use these settings; running ones keep theirs until they restart.${
    kind === "ollama" ? " Flockdeck's Ollama server starts again with its new settings once none of its sessions are running." : kind === "mlxasm" ? " mlx-asm starts again with its new settings once none of its sessions are running." : ""
  }`;

/** Where mlx-asm comes from: the user builds it, and Flockdeck only runs it. */
export const programHint = "The full path of the mlx-asm you built from github.com/lintware/mlx-asm. Empty finds mlx-asm on PATH.";

export const draftHint = "Optional. A smaller draft model's .gguf file, which makes answers faster.";

export const ollamaModelHint = "A name from ollama.com/library with its size, such as qwen3-coder:30b. Save, then Download model.";

/** What the context length costs. */
export const cacheHint = "How the context is kept in GPU memory. q8_0 takes half the memory of f16, q4_0 a quarter, and answers a little less well.";

export const contextHint = "Tokens. Claude Code needs about 64k. A longer context takes more GPU memory.";
