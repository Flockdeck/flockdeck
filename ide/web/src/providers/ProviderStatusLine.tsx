// What the server Flockdeck runs for an Ollama provider is doing: stopped,
// starting, downloading, loading, ready or refused, with any warning.
import type { Provider } from "../../../proto/ts/proto.ts";
import { statusText } from "./setup.ts";
import { useProviderStatus } from "./status.ts";

export function ProviderStatusLine(p: { provider: Pick<Provider, "id" | "kind" | "name"> | undefined; named?: boolean }) {
  const st = useProviderStatus(p.provider).value;
  const text = statusText(st);
  if (!text) return null;
  return (
    <span class={"provider-status provider-" + st!.state} role="status">
      {p.named ? `${p.provider!.name}: ${text}` : text}
      {st!.warning && <span class="provider-warning">{st!.warning}</span>}
    </span>
  );
}
