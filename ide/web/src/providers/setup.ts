// How a provider is set up and what its server is doing: the text of the
// Settings pages, the provider form and the status line, which load on
// demand.
import { ProviderExtraEnv, ProviderReservedEnv, type EnvPair, type Provider, type ProviderKind, type ProviderStatus } from "../../../proto/ts/proto.ts";
import { sizeText } from "../app/text.ts";

export const kindNames: Record<ProviderKind, string> = {
  anthropic: "Anthropic",
  custom: "Anthropic-compatible service",
  ollama: "Local (Ollama)",
  mlxasm: "Local (mlx-asm)",
};

/** The program Flockdeck runs for a provider of a kind whose server runs on the machine. */
const programNames: Partial<Record<ProviderKind, string>> = { ollama: "Ollama", mlxasm: "mlx-asm" };

/** A provider's extra variables as lines of NAME=value, for editing. */
export const envText = (env: readonly EnvPair[] | undefined) => (env ?? []).map((e) => `${e.name}=${e.value}`).join("\n");

/** The variables typed as lines of NAME=value, or why they cannot be kept, as the host judges them. Blank lines are skipped. */
export function parseEnv(text: string): { env: EnvPair[] } | { error: string } {
  const env: EnvPair[] = [];
  for (const raw of text.split("\n")) {
    const line = raw.trim();
    if (!line) continue;
    const at = line.indexOf("=");
    const name = at < 0 ? line : line.slice(0, at).trim();
    const value = at < 0 ? "" : line.slice(at + 1).trim();
    if (!/^(ANTHROPIC|CLAUDE_CODE)_[A-Z0-9_]+$/.test(name) && !ProviderExtraEnv.includes(name))
      return { error: `${name} cannot be set. A variable starts with ANTHROPIC_ or CLAUDE_CODE_, or is one of ${ProviderExtraEnv.join(", ")}.` };
    if (/_(TOKEN|KEY|SECRET)$/.test(name) || name === "ANTHROPIC_CUSTOM_HEADERS") return { error: `Put the token in the Token field, not in ${name}.` };
    if (ProviderReservedEnv.includes(name)) return { error: `${name} cannot be set. The address and Token fields say where requests go and how they sign in.` };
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
export const statusText = (st: ProviderStatus | undefined, kind?: ProviderKind): string => statusParts(st, "", kind).join("");

/** Where a download was when it was first seen: when, and how many bytes it had. */
export interface Sample {
  at: number;
  done: number;
}

/**
 * About how long a download has left, at the speed it has gone since start,
 * as ", about 12 minutes left": "" until it has gone on for ten seconds.
 */
export function leftText(start: Sample, done: number, total: number, now: number): string {
  const secs = (now - start.at) / 1000;
  const got = done - start.done;
  if (secs < 10 || got <= 0) return "";
  const left = ((total - done) / got) * secs;
  return left < 90 ? ", about a minute left" : left < 5400 ? `, about ${Math.round(left / 60)} minutes left` : `, about ${Math.round(left / 3600)} hours left`;
}

/**
 * statusText in two: what is happening, read out as it changes, and how far
 * a download has got, shown after it but not read out at every percent.
 */
export function statusParts(st: ProviderStatus | undefined, left = "", kind?: ProviderKind): [string, string] {
  if (st?.state === "downloading" && st.total) return ["Downloading the model", `: ${sizeText(st.completed ?? 0)} of ${sizeText(st.total)}${left}`];
  return [stateText(st, kind), ""];
}

function stateText(st: ProviderStatus | undefined, kind: ProviderKind = "ollama"): string {
  switch (st?.state) {
    case "stopped":
      return "Stopped. It starts with the first session.";
    case "starting":
      // mlx-asm loads its model before it answers.
      return kind === "mlxasm" ? "Starting mlx-asm and loading the model..." : `Starting ${programNames[kind] ?? "the server"}...`;
    case "downloading":
      return "Downloading the model...";
    case "loading":
      return "Loading the model into GPU memory...";
    case "ready":
      return st.vram ? `Ready, using ${sizeText(st.vram)} of GPU memory` : "Ready";
    case "refused":
      return `Not running: ${st.reason || "it stopped"}`;
  }
  return "";
}

/**
 * Whether a status says an Ollama provider's model is missing, or its
 * download failed, so a download is the next step. mlx-asm runs a file the
 * user gives, which nothing here downloads.
 */
export const needsDownload = (st: ProviderStatus | undefined, kind: ProviderKind | undefined) =>
  kind === "ollama" && st?.state === "refused" && (st.code === "model_missing" || st.code === "pull_failed");

/** What a provider's row says it runs on. */
export function providerLine(p: Provider): string {
  if (p.kind === "mlxasm") return [kindNames.mlxasm, `port ${p.port}`, fileName(p.modelPath)].filter(Boolean).join(", ");
  const where = p.kind === "ollama" ? `Ollama on port ${p.port}` : p.baseUrl;
  return [kindNames[p.kind], where, p.model].filter(Boolean).join(", ");
}

/** The last part of a path, on any system. */
function fileName(path: string | undefined): string {
  return path?.split(/[\\/]/).pop() ?? "";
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
 * kept token stays: the same kind, the same scheme, host and port for its
 * address and for where it lists its models, and the same variables.
 */
export function sameServer(a: Provider, b: Provider): boolean {
  const models = (p: Provider) => origin(p.modelsUrl || p.baseUrl);
  return a.kind === b.kind && origin(a.baseUrl) === origin(b.baseUrl) && models(a) === models(b) && envText(a.env) === envText(b.env);
}
