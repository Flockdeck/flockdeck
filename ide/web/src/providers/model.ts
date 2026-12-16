// What the window says about providers, the servers sessions run on, in
// every view: their ids and names. setup.ts has what only Settings and the
// status line need, so it stays out of the first paint.
import type { Provider, ProviderKind } from "../../../proto/ts/proto.ts";

/** The built-in provider's id: Claude Code as it is set up on the computer. */
export const anthropicId = "anthropic";

/** Whether Flockdeck runs a provider of this kind's server itself, on the machine. */
export const runsHere = (kind: ProviderKind | undefined) => kind === "ollama" || kind === "mlxasm";

/** Whether id names the built-in provider, as none does. */
export const isAnthropic = (id: string | undefined) => !id || id === anthropicId;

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
