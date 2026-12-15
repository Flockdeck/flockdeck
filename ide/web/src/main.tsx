import { render } from "preact";
import "@fontsource/archivo/400.css";
import "@fontsource/archivo/600.css";
import "@fontsource/archivo/700.css";
import "@fontsource/red-hat-mono/400.css";
import "@fontsource/red-hat-mono/700.css";
import "./styles/tokens.css";
import "./styles/base.css";
import "./styles/controls.css";
import "./styles/shell.css";
import { Controller } from "./app/controller.ts";
import { viewportOf } from "./app/layout.ts";
import { App } from "./app/ctx.ts";
import { useEffect, useState } from "preact/hooks";
import type { ContextMenus as Menus } from "./app/contextmenu.tsx";
import { Adaptive } from "./phone/app/Adaptive.tsx";
import { createClient, type Connect } from "./net/client.ts";
import { retryOnReturn } from "./net/wake.ts";
import { takeToken, webSocketConnect } from "./net/socket.ts";
import { bootRemote } from "./pair/boot.ts";

// The context menus load after the first screen: until then a long press or
// right click gets the browser's menu.
function ContextMenus(p: Parameters<typeof Menus>[0]) {
  const [Loaded, setLoaded] = useState<typeof Menus>();
  useEffect(() => void import("./app/contextmenu.tsx").then((m) => setLoaded(() => m.ContextMenus)), []);
  return Loaded ? <Loaded {...p} /> : null;
}

async function connection(): Promise<Connect> {
  // The dev server can run the window against a host held in memory.
  if (import.meta.env.DEV && new URLSearchParams(location.search).has("fake")) {
    return (await import("./net/demo.ts")).demoHost().connect;
  }
  takeToken();
  return webSocketConnect();
}

// The remote build is made with the relay's address, and is a different client
// from the one a host serves.
const relay: string | undefined = import.meta.env.VITE_RELAY;
const query = new URLSearchParams(location.search);
const preview = import.meta.env.DEV ? query.get("pair") : null;
if (relay) {
  const root = document.getElementById("app")!;
  void bootRemote(root, () => import("./pair/start.tsx").then((m) => m.startRemote(relay, root)));
} else if (preview) {
  void import("./pair/preview.tsx").then((m) => m.previewPairing(preview, document.getElementById("app")!));
} else void connection().then((connect) => {
  const app = new Controller(createClient(connect), localStorage, viewportOf(window));
  retryOnReturn(window, () => app.transport.retryNow());
  // A new address typed into this tab changes only the fragment: no reload.
  addEventListener("hashchange", () => {
    takeToken();
    app.transport.retryNow();
  });
  if (import.meta.env.DEV && ["remote", "view"].includes(query.get("fake") ?? "")) {
    return void import("./pair/preview.tsx").then((m) => m.previewRemote(app, document.getElementById("app")!));
  }
  render(
    <App.Provider value={app}>
      <Adaptive />
      <ContextMenus say={(text) => app.say(text)} />
    </App.Provider>,
    document.getElementById("app")!,
  );
});
