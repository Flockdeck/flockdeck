// The name on a session that runs on a provider other than Anthropic, which
// reads the providers' list: ProviderBadge.tsx loads it only for such a session.
import { providerName } from "./model.ts";
import { useProviders } from "./state.ts";

export function ProviderName(p: { id: string | undefined }) {
  const name = providerName(useProviders(), p.id);
  return (
    <span class="tag-label provider-badge" title={`Runs on ${name}`}>
      {name}
    </span>
  );
}
