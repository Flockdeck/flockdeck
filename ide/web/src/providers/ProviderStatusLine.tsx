// What the server Flockdeck runs for an Ollama provider is doing: stopped,
// starting, downloading, loading, ready or refused, with any warning.
import type { Provider } from "../../../proto/ts/proto.ts";
import { statusParts } from "./setup.ts";
import { useProviderStatus } from "./status.ts";
import { SiteLinks } from "../app/sitelinks.tsx";

export function ProviderStatusLine(p: { provider: Pick<Provider, "id" | "kind" | "name"> | undefined; named?: boolean }) {
  const st = useProviderStatus(p.provider).value;
  const [text, progress] = statusParts(st);
  if (!text) return null;
  return (
    <span class={"provider-status provider-" + st!.state}>
      <span role="status">
        <SiteLinks text={p.named ? `${p.provider!.name}: ${text}` : text} />
      </span>
      {progress}
      {st!.warning && <span class="provider-warning">{st!.warning}</span>}
    </span>
  );
}
