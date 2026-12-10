// The entry of the remote build. The relay's address is built in: neither the
// link nor anything from the connection can name one (ide/docs/channel.md section 1).
import { render } from "preact";
import { relayTunnels } from "../net/remote/relay.ts";
import { loadSecure } from "../net/remote/secure.ts";
import { createVault, indexedKeyValue } from "../net/remote/vault.ts";
import { takeFragment } from "./link.ts";
import { incomingLinks, RemoteRoot } from "./RemoteRoot.tsx";
import { ContextMenus } from "../app/contextmenu.tsx";

export async function startRemote(relay: string, root: HTMLElement): Promise<void> {
  // Read, and out of the address, before anything is waited for.
  const incoming = incomingLinks(takeFragment(location, history));
  addEventListener("hashchange", () => {
    const fragment = takeFragment(location, history);
    if (fragment) incoming.set({ fragment });
  });
  root.textContent = "Loading...";
  try {
    const remote = { secure: await loadSecure(), vault: createVault(indexedKeyValue()), tunnels: relayTunnels(relay) };
    root.textContent = "";
    render(
      <>
        <RemoteRoot remote={remote} incoming={incoming} />
        <ContextMenus />
      </>,
      root,
    );
  } catch {
    root.textContent = "This page did not load completely. Reload it. It needs a current browser.";
  }
}
