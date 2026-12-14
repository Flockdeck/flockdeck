// The provider and model a new session is started with, for the desk's New
// session and the phone's Start alike.
import { useState } from "preact/hooks";
import { Select } from "../controls/index.ts";
import { useApp } from "../app/ctx.ts";
import { models } from "../sessions/model.ts";
import { ModelField } from "./ModelField.tsx";
import { effectiveProvider, isAnthropic, providerName, providerOptions } from "./model.ts";
import { useProviders } from "./state.ts";

export type ProviderChoice = ReturnType<typeof useProviderChoice>;

/**
 * The provider chosen for a new session, and what it runs on with the
 * session's role and project. onSwitch is called when a choice changes what
 * the session runs on: Claude's model names mean nothing to another server,
 * and its ids nothing to Claude.
 */
export function useProviderChoice(roleProvider: string | undefined, onSwitch: () => void) {
  const app = useApp();
  const providers = useProviders();
  const [id, setId] = useState("");
  // What an empty choice runs on, and what the session will run on.
  const inherited = effectiveProvider(roleProvider, app.project?.provider);
  const runsOn = effectiveProvider(id, inherited);
  const local = !isAnthropic(runsOn);
  return {
    providers,
    id,
    inherited,
    runsOn,
    local,
    /** The provider's name when it is not Anthropic, for the lines that say so. */
    localName: local ? providerName(providers, runsOn) : undefined,
    runsOnProvider: providers.find((x) => x.id === runsOn),
    choose(next: string) {
      if (effectiveProvider(next, inherited) !== runsOn) onSwitch();
      setId(next);
    },
  };
}

/**
 * The provider picker, shown once there is more than Anthropic to pick, and
 * the model field for what the session runs on: Claude's models, or a model
 * id typed with the server's list offered.
 */
export function ProviderModelFields(p: { choice: ProviderChoice; model: string; onModel: (model: string) => void }) {
  const c = p.choice;
  return (
    <>
      {c.providers.length > 1 && (
        <Select label="Provider" value={c.id} options={providerOptions(c.providers, `${providerName(c.providers, c.inherited)} (default)`)} onInput={c.choose} />
      )}
      {c.local ? (
        <ModelField providerId={c.runsOn} value={p.model} onInput={p.onModel} hint={`Empty runs the model ${c.localName} is set to.`} />
      ) : (
        <Select label="Model" value={p.model} options={models} onInput={p.onModel} />
      )}
    </>
  );
}
