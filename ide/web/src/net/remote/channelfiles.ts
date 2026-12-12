// The remote client's channel code: Go's loader for WebAssembly and the module
// it runs. The remote build's index.html asks for both as the page opens, so
// that they download beside the page's own scripts rather than after them.
export const loaderPath = "/wasm_exec.js";
export const wasmPath = "/secure.wasm";

/**
 * The head links that start both downloads. A browser uses a preloaded file
 * only for a request that matches it: the module is fetched, a same-origin
 * CORS request, hence crossorigin; the loader is a classic script. Neither
 * names a type, which a browser may take as a reason not to preload.
 */
export const channelPreloads: Record<string, string | boolean>[] = [
  { rel: "preload", href: wasmPath, as: "fetch", crossorigin: true },
  { rel: "preload", href: loaderPath, as: "script" },
];
