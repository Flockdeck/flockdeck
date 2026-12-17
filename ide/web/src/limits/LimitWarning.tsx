// The warning before a session starts on Anthropic while Claude's usage has
// run out: such a session would stop at its first prompt.
import { Banner } from "../controls/index.ts";
import { limitTitle } from "./words.ts";
import { useLimits } from "./state.ts";

/**
 * onAnthropic: the session to start runs on Anthropic. canChoose: there is
 * another provider to choose. addWhere names where providers are added in
 * this layout.
 */
export function LimitWarning(p: { onAnthropic: boolean; canChoose: boolean; addWhere: string }) {
  const limits = useLimits();
  if (!p.onAnthropic || !limits?.limited) return null;
  return (
    <Banner tone="warning" title={limitTitle(limits)}>
      <span>
        A session on Anthropic would stop at its first prompt.{" "}
        {p.canChoose ? "Choose another provider under Options, or wait." : `Add a provider in ${p.addWhere} to run on another model meanwhile.`}
      </span>
    </Banner>
  );
}
