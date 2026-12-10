// The hashes to publish for a built remote client, so that anyone can build the
// same sources and compare with what a web host serves (section 8.7 of the
// remote channel specification). Run build:remote first, with the same relay,
// Node, Go and package-lock.json.
//   npm run hash:remote            print them
//   npm run hash:remote -- FILE    compare with a printed list; exit 1 if not
import { createHash } from "node:crypto";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { brotliDecompressSync, gunzipSync } from "node:zlib";

const out = join(fileURLToPath(new URL("..", import.meta.url)), "dist-remote");
const sha256 = (data) => createHash("sha256").update(data).digest("hex");

const all = readdirSync(out, { recursive: true, withFileTypes: true })
  .filter((e) => e.isFile())
  .map((e) => join(e.parentPath, e.name).slice(out.length + 1).replaceAll("\\", "/"))
  .sort();

// The compressed copies are left out of the list. Each stands for the file of
// its name without .br or .gz, which is listed and is what a browser runs once
// it unpacks the copy. So each must unpack to exactly that file.
const unpack = { br: brotliDecompressSync, gz: gunzipSync };
for (const f of all) {
  const m = /^(.+)\.(br|gz)$/.exec(f);
  if (m && !unpack[m[2]](readFileSync(join(out, f))).equals(readFileSync(join(out, m[1])))) {
    console.error(`${f} does not unpack to ${m[1]}.`);
    process.exit(1);
  }
}
const files = all.filter((f) => !/\.(br|gz)$/.test(f));
const lines = files.map((f) => `${sha256(readFileSync(join(out, f)))}  ${f}`);
const list = lines.join("\n") + "\n";

const published = process.argv[2];
if (published) {
  const same = readFileSync(published, "utf8").replaceAll("\r\n", "\n").replace(/^all .*\n/m, "") === list;
  console.log(same ? "The build matches." : "The build does NOT match.");
  process.exit(same ? 0 : 1);
}
process.stdout.write(list + `all ${sha256(list)}\n`);
