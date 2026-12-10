// Writes name.gz, and with --br name.br, beside each built file that text
// compression helps, for a server to send in place of name to a browser that
// accepts it. Neither host compresses as it serves. The bytes are the same on
// every build: Node's gzip header has no time in it.
//   node scripts/compress.mjs DIR [--br]
import { readdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { brotliCompressSync, constants, gzipSync } from "node:zlib";

const [dir, ...flags] = process.argv.slice(2);
if (!dir) {
  console.error("usage: node scripts/compress.mjs DIR [--br]");
  process.exit(1);
}
const brotli = flags.includes("--br");
// Fonts and images are compressed already.
const text = /\.(js|mjs|css|html|svg|json|webmanifest|wasm|txt)$/;

for (const e of readdirSync(dir, { recursive: true, withFileTypes: true })) {
  if (!e.isFile() || !text.test(e.name)) continue;
  const path = join(e.parentPath, e.name);
  const data = readFileSync(path);
  const write = (suffix, packed) => {
    // A small file can come out no smaller; then the server sends it as it is.
    if (packed.length < data.length * 0.9) writeFileSync(path + suffix, packed);
  };
  write(".gz", gzipSync(data, { level: 9 }));
  if (brotli) write(".br", brotliCompressSync(data, { params: { [constants.BROTLI_PARAM_QUALITY]: 11, [constants.BROTLI_PARAM_SIZE_HINT]: data.length } }));
}
