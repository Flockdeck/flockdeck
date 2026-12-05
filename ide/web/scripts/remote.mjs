// Builds the remote browser client into dist-remote: the same sources as the
// local one, with the relay's address built in, plus the channel compiled to
// WebAssembly and Go's loader for it.
//   FLOCKDECK_RELAY=wss://relay.example npm run build:remote
import { execFileSync } from "node:child_process";
import { copyFileSync, readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import { brotliCompressSync, constants, gzipSync } from "node:zlib";

const web = fileURLToPath(new URL("..", import.meta.url));
const out = join(web, "dist-remote");
const relay = process.env.FLOCKDECK_RELAY ?? "";
if (!/^wss?:\/\/[a-z0-9.-]+(:\d{1,5})?$/.test(relay)) {
  console.error("set FLOCKDECK_RELAY to the relay's origin, such as wss://relay.example");
  process.exit(1);
}

const require = createRequire(import.meta.url);
const vite = join(dirname(require.resolve("vite/package.json")), "bin", "vite.js");
execFileSync(process.execPath, [vite, "build", "--outDir", out, "--emptyOutDir"], {
  cwd: web,
  stdio: "inherit",
  env: { ...process.env, VITE_RELAY: relay },
});
// -trimpath and no build id, so the same sources give the same bytes.
execFileSync("go", ["build", "-p", "1", "-trimpath", "-buildvcs=false", "-ldflags", "-s -w -buildid=", "-o", join(out, "secure.wasm"), "./wasm"], {
  // web has a go.mod of its own, to keep node_modules out of the module.
  cwd: join(web, ".."),
  stdio: "inherit",
  env: { ...process.env, GOOS: "js", GOARCH: "wasm", CGO_ENABLED: "0" },
});
const goroot = execFileSync("go", ["env", "GOROOT"], { encoding: "utf8" }).trim();
copyFileSync(join(goroot, "lib", "wasm", "wasm_exec.js"), join(out, "wasm_exec.js"));
// The static server sends these to a browser that accepts them: the module is
// about 10 MB raw and 2 MB with Brotli.
const wasm = readFileSync(join(out, "secure.wasm"));
writeFileSync(join(out, "secure.wasm.br"), brotliCompressSync(wasm, { params: { [constants.BROTLI_PARAM_QUALITY]: 11 } }));
writeFileSync(join(out, "secure.wasm.gz"), gzipSync(wasm, { level: 9 }));
