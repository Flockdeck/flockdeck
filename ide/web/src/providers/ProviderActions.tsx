// What can be done to a provider, wherever providers are listed: test it,
// download an Ollama provider's model, remove it, add one from a preset.
import { useState } from "preact/hooks";
import type { Provider, ProviderList, ProviderPreset } from "../../../proto/ts/proto.ts";
import { ErrorText, Select } from "../controls/index.ts";
import { useAction } from "../app/action.ts";
import type { Controller } from "../app/controller.ts";
import { useApp } from "../app/ctx.ts";
import { hostHas, whyHostCannot } from "../app/hostcaps.ts";
import type { Loaded } from "../app/load.ts";
import { OwnerButton } from "../app/owner.tsx";
import { ownerOnly } from "../devices/model.ts";
import { needsDownload } from "./setup.ts";
import { useProviderStatus } from "./status.ts";
import { errorText } from "../app/errors.ts";

/** Why providers cannot be listed or changed from this window, or undefined. */
export function whyNoProviders(app: Controller): string | undefined {
  if (app.watchOnly) return `${ownerOnly}.`;
  return whyHostCannot(app, "providers");
}

/**
 * Downloads an Ollama provider's model, only when clicked: a model is many
 * gigabytes. The status line shows the download as it goes.
 */
export function DownloadButton(p: { provider: Provider }) {
  const app = useApp();
  const status = useProviderStatus(p.provider);
  const pulling = useAction();
  const cancelling = useAction();
  if (p.provider.kind !== "ollama") return null;
  const st = status.value;
  const downloading = st?.state === "downloading";
  const busy = pulling.busy || downloading;
  // A download needs Ollama: the status line beside says where to get it.
  const noOllama = st?.state === "refused" && st.code === "not_installed";
  return (
    <>
      <OwnerButton
        small
        variant={needsDownload(st, "ollama") ? "primary" : undefined}
        disabledReason={noOllama ? "Install Ollama from ollama.com first" : undefined}
        busyLabel={busy ? "Downloading..." : undefined}
        onClick={() => void pulling.run(() => app.transport.call("providers.pull", { id: p.provider.id }))}
        label={`Download ${p.provider.model} for ${p.provider.name}`}
      >
        Download model
      </OwnerButton>
      {/* Many gigabytes: one that was not meant, or that the connection is too slow for, can be stopped. What came down is kept, so Download model goes on from there. */}
      {downloading && hostHas(app, "cancelPull") && (
        <OwnerButton small label={`Pause the download of ${p.provider.model}`} onClick={() => void cancelling.run(() => app.transport.call("providers.cancelPull", { id: p.provider.id }))}>
          Pause download
        </OwnerButton>
      )}
      {pulling.error && <ErrorText>{pulling.error}</ErrorText>}
      {cancelling.error && <ErrorText>{cancelling.error}</ErrorText>}
    </>
  );
}

/**
 * Test, with what the last test of each provider said: "Reachable" or why
 * not. busy is the id of the provider being tested.
 */
export function useProviderTests() {
  const app = useApp();
  const [tested, setTested] = useState<Record<string, string>>({});
  const testing = useAction<string>();
  const test = (x: Provider) =>
    testing.run(async () => {
      setTested((t) => ({ ...t, [x.id]: "" }));
      try {
        await app.transport.call("providers.test", { id: x.id });
        setTested((t) => ({ ...t, [x.id]: "Reachable" }));
        // mlx-asm was started for the test, and says what it serves.
        if (x.kind === "mlxasm") {
          const { models } = await app.transport.call("providers.models", { id: x.id });
          setTested((t) => ({ ...t, [x.id]: servingText(models) }));
        }
      } catch (e) {
        setTested((t) => ({ ...t, [x.id]: errorText(e, app.machine) }));
      }
    }, x.id);
  return { tested, busy: testing.busy, test };
}

/** Asks before removing x. A refusal (a project or role still names it) shows in the confirmation. */
export function askRemove(app: Controller, list: Loaded<ProviderList>, x: Provider) {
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
}

/** What a tested mlx-asm says it serves. */
export const servingText = (models: readonly string[]) => (models.length ? `Ready, serving ${models.join(", ")}` : "Reachable");

/** A preset as the form starts with it. */
export const fromPreset = (preset: ProviderPreset): Provider => ({ ...preset.provider, id: "" });

/**
 * Choose a kind of provider, then Add opens the form for it. A kind that
 * cannot run on the machine is listed, and says why when chosen.
 */
export function AddProvider(p: { presets: readonly ProviderPreset[]; onAdd: (start: Provider) => void }) {
  const [preset, setPreset] = useState("");
  const unavailable = p.presets.find((x) => x.id === preset)?.unavailable;
  return (
    <div class="actions">
      <Select label="Add" value={preset} options={[{ value: "", label: "Choose a kind" }, ...p.presets.map((x) => ({ value: x.id, label: x.name }))]} onInput={setPreset} hint={unavailable} />
      <OwnerButton
        disabledReason={!preset ? "Choose a kind of provider" : unavailable}
        onClick={() => {
          const found = p.presets.find((x) => x.id === preset);
          if (found) p.onAdd(fromPreset(found));
        }}
      >
        Add provider...
      </OwnerButton>
    </div>
  );
}
