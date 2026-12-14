// What the window says about providers: the servers sessions run on.
import type { EnvPair, Provider, ProviderKind, ProviderStatus } from "../../../proto/ts/proto.ts";
import { sizeText } from "../app/text.ts";

/** The built-in provider's id: Claude Code as it is set up on the computer. */
export const anthropicId = "anthropic";

/** Whether id names the built-in provider, as none does. */
export const isAnthropic = (id: string | undefined) => !id || id === anthropicId;

export const kindNames: Record<ProviderKind, string> = {
  anthropic: "Anthropic",
  custom: "Anthropic-compatible service",
  ollama: "Local (Ollama)",
};

/** A provider's name, by id; one this window does not know is still not Anthropic. */
export function providerName(list: readonly Pick<Provider, "id" | "name">[] | undefined, id: string | undefined): string {
  if (isAnthropic(id)) return "Anthropic";
  return list?.find((p) => p.id === id)?.name ?? "another provider";
}

/**
 * The choices of a provider picker. inherit, when given, is the empty choice
 * that leaves it to what comes next (the role, the project), named with what
 * that is now.
 */
export function providerOptions(list: readonly Pick<Provider, "id" | "name">[], inherit?: string): { value: string; label: string }[] {
  const own = list.map((p) => ({ value: p.id, label: p.name }));
  return inherit === undefined ? own : [{ value: "", label: inherit }, ...own];
}

/**
 * The provider a new session runs on: the one chosen for it, else its
 * role's, else its project's, else Anthropic, as the host picks it.
 */
export const effectiveProvider = (...named: (string | undefined)[]): string => named.find((id) => !!id) ?? anthropicId;

/** A provider's extra variables as lines of NAME=value, for editing. */
export const envText = (env: readonly EnvPair[] | undefined) => (env ?? []).map((e) => `${e.name}=${e.value}`).join("\n");

/** Names a provider may set beside Claude's own; the host checks them again. */
const extraNames = ["MAX_THINKING_TOKENS", "API_TIMEOUT_MS", "DISABLE_TELEMETRY"];

/** The variables typed as lines of NAME=value, or why they cannot be kept. Blank lines are skipped. */
export function parseEnv(text: string): { env: EnvPair[] } | { error: string } {
  const env: EnvPair[] = [];
  for (const raw of text.split("\n")) {
    const line = raw.trim();
    if (!line) continue;
    const at = line.indexOf("=");
    const name = at < 0 ? line : line.slice(0, at).trim();
    const value = at < 0 ? "" : line.slice(at + 1).trim();
    if (!/^(ANTHROPIC|CLAUDE_CODE)_[A-Z0-9_]+$/.test(name) && !extraNames.includes(name))
      return { error: `${name} cannot be set. A variable starts with ANTHROPIC_ or CLAUDE_CODE_, or is one of ${extraNames.join(", ")}.` };
    if (/_(TOKEN|KEY|SECRET)$/.test(name) || name === "ANTHROPIC_CUSTOM_HEADERS") return { error: `Put the token in the Token field, not in ${name}.` };
    if (!value) return { error: `${name} needs a value.` };
    if (env.some((e) => e.name === name)) return { error: `${name} is set twice.` };
    env.push({ name, value });
  }
  return { env };
}

/**
 * What the server Flockdeck runs for a provider is doing, as a line of text;
 * empty for a provider whose server Flockdeck does not run.
 */
export function statusText(st: ProviderStatus | undefined): string {
  switch (st?.state) {
    case "stopped":
      return "Stopped. It starts with the first session.";
    case "starting":
      return "Starting Ollama...";
    case "downloading":
      return st.total ? `Downloading the model: ${sizeText(st.completed ?? 0)} of ${sizeText(st.total)}` : "Downloading the model...";
    case "loading":
      return "Loading the model into GPU memory...";
    case "ready":
      return st.vram ? `Ready, using ${sizeText(st.vram)} of GPU memory` : "Ready";
    case "refused":
      return `Not running: ${st.reason || "it stopped"}`;
  }
  return "";
}

/** Whether a status says the model is missing, so a download is the next step. */
export const needsDownload = (st: ProviderStatus | undefined) => st?.state === "refused" && st.code === "model_missing";

/** What a provider's row says it runs on. */
export function providerLine(p: Provider): string {
  const where = p.kind === "ollama" ? `Ollama on port ${p.port}` : p.baseUrl;
  return [kindNames[p.kind], where, p.model].filter(Boolean).join(", ");
}

/** The scheme, host and port of an address, or the text when it is not one. */
function origin(address: string | undefined): string {
  try {
    return new URL(address ?? "").origin;
  } catch {
    return address ?? "";
  }
}

/**
 * Whether b sends its requests where a does, as the host judges whether a
 * kept token stays: the same kind, and the same scheme, host and port for
 * its address and for where it lists its models.
 */
export function sameServer(a: Provider, b: Provider): boolean {
  const models = (p: Provider) => origin(p.modelsUrl || p.baseUrl);
  return a.kind === b.kind && origin(a.baseUrl) === origin(b.baseUrl) && models(a) === models(b);
}
