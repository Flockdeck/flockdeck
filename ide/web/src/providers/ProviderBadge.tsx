// The mark on a session that runs on a provider other than Anthropic.
import { isAnthropic, providerName } from "./model.ts";
import { useProviders } from "./state.ts";

/** Nothing for a session on Anthropic. */
export function ProviderBadge(p: { id: string | undefined }) {
  if (isAnthropic(p.id)) return null;
  return <Named id={p.id} />;
}

// Apart, so that only a session on another provider reads the list.
function Named(p: { id: string | undefined }) {
  const name = providerName(useProviders(), p.id);
  return (
    <span class="tag-label provider-badge" title={`Runs on ${name}`}>
      {name}
    </span>
  );
}
