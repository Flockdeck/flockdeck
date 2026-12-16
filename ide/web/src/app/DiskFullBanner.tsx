// The banner DiskFull shows, in a piece of its own: it loads when there is
// something to say, not with the first paint.
import { Banner } from "../controls/index.ts";

export function DiskFullBanner(p: { said: string }) {
  return (
    <Banner tone="error" title="Flockdeck cannot save">
      <span class="grow">{p.said}</span>
    </Banner>
  );
}
