// p-more, without the devices, notification and update rows, which come with
// the cards and push work and with milestone 5.
import { useContext } from "preact/hooks";
import { useApp } from "../../app/ctx.ts";
import { Button } from "../../controls/index.ts";
import { RemoteContext, Sealed } from "../../devices/Remote.tsx";

export function More(p: { onFullIde: () => void }) {
  const app = useApp();
  const remote = useContext(RemoteContext);
  return (
    <div class="phone-page">
      <h2>{app.machine}</h2>
      <Button onClick={p.onFullIde}>Open the full IDE</Button>
      <p class="muted">It is not designed for narrow screens.</p>
      {remote && <Button onClick={() => remote.leave()}>Choose another machine</Button>}
      <Sealed />
    </div>
  );
}
