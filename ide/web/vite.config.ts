import { defineConfig } from "vite";
import { gzipSync } from "node:zlib";
import { checkBudgets } from "./src/bundle/budget.ts";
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
    {
      // The host's build fails when a first load grows past its budget
      // (src/bundle/budget.ts). Sizes are gzip's, as the host sends them.
      name: "flockdeck-size-budget",
      apply: () => !process.env.VITE_RELAY,
      generateBundle(_, bundle) {
        const chunks = Object.values(bundle).flatMap((c) =>
          c.type === "chunk" ? [{ file: c.fileName, imports: c.imports, packed: gzipSync(c.code, { level: 9 }).length }] : [],
        );
        const { sizes, over } = checkBudgets(chunks);
        for (const s of sizes) this.info(`${s.label}: ${(s.size / 1024).toFixed(1)} KB gzip`);
        if (over.length) this.error(over.join(" "));
      },
    },
  ],
  oxc: { jsx: { runtime: "automatic", importSource: "preact" } },
  build: {
    outDir: "../internal/webui/dist",
    emptyOutDir: true,
    assetsInlineLimit: 0,
    // The page links no modules to preload, and the loader of a view's chunks
    // falls back to rel=preload where modulepreload is missing: the polyfill
    // would only add to the entry.
    modulePreload: { polyfill: false },
  },
  server: { host: "127.0.0.1", fs: { allow: [".."] } },
});
