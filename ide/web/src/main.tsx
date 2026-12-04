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
import { App } from "./app/ctx.ts";
import { Shell } from "./app/Shell.tsx";
import { createClient, type Connect } from "./net/client.ts";
import { takeToken, webSocketConnect } from "./net/socket.ts";

async function connection(): Promise<Connect> {
  // The dev server can run the window against a host held in memory.
  if (import.meta.env.DEV && new URLSearchParams(location.search).has("fake")) {
    return (await import("./net/demo.ts")).demoHost().connect;
  }
  const token = takeToken();
  // With no token there is nothing to try.
  if (!token) {
    return (handlers) => {
      queueMicrotask(() => handlers.close(true));
      return { send: () => {}, close: () => {} };
    };
  }
  return webSocketConnect(token);
}

void connection().then((connect) => {
  const app = new Controller(createClient(connect), localStorage, innerWidth);
  render(
    <App.Provider value={app}>
      <Shell />
    </App.Provider>,
    document.getElementById("app")!,
  );
});
