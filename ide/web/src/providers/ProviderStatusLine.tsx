// What the server Flockdeck runs for a local provider is doing: stopped,
// starting, downloading, loading, ready or refused, with any warning.
import { useRef } from "preact/hooks";
import type { Provider } from "../../../proto/ts/proto.ts";
import { leftText, statusParts, type Sample } from "./setup.ts";
import { useProviderStatus } from "./status.ts";
import { SiteLinks } from "../app/sitelinks.tsx";

export function ProviderStatusLine(p: { provider: Pick<Provider, "id" | "kind" | "name"> | undefined; named?: boolean }) {
  const st = useProviderStatus(p.provider).value;
  // The time left is reckoned from the first progress seen, or from where a download that started again is.
  const start = useRef<Sample | undefined>(undefined);
  const done = st?.completed ?? 0;
  if (st?.state !== "downloading" || !st.total) start.current = undefined;
  else if (!start.current || done < start.current.done) start.current = { at: Date.now(), done };
  const [text, progress] = statusParts(st, start.current && st?.total ? leftText(start.current, done, st.total, Date.now()) : "", p.provider?.kind);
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
