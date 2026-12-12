import { defineConfig } from "vite";
import { channelPreloads } from "./src/net/remote/channelfiles.ts";

// The host serves the result with a policy that allows only its own files, so
// nothing is inlined as a data: URL and nothing is fetched from elsewhere.
export default defineConfig({
  plugins: [
    {
      // The remote build cannot show anything until it has the channel's
      // module, megabytes that the page's scripts would otherwise ask for
      // only two scripts later.
      name: "flockdeck-channel-preload",
      transformIndexHtml: () => (process.env.VITE_RELAY ? channelPreloads.map((attrs) => ({ tag: "link", attrs, injectTo: "head" as const })) : []),
    },
  ],
  oxc: { jsx: { runtime: "automatic", importSource: "preact" } },
  build: {
    outDir: "../internal/webui/dist",
    emptyOutDir: true,
    assetsInlineLimit: 0,
  },
  server: { host: "127.0.0.1", fs: { allow: [".."] } },
});
