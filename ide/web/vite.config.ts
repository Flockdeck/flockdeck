import { defineConfig } from "vite";

// The host serves the result with a policy that allows only its own files, so
// nothing is inlined as a data: URL and nothing is fetched from elsewhere.
export default defineConfig({
  oxc: { jsx: { runtime: "automatic", importSource: "preact" } },
  build: {
    outDir: "../internal/webui/dist",
    emptyOutDir: true,
    assetsInlineLimit: 0,
  },
  server: { host: "127.0.0.1", fs: { allow: [".."] } },
});
