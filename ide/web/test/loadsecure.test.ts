// The remote client fetches its channel code before anything shows. Its two
// files are asked for at once, not one after the other, and the page has
// started both downloads before its scripts run.
import { test } from "node:test";
import assert from "node:assert/strict";
import { loadSecure } from "../src/net/remote/secure.ts";
import { channelPreloads } from "../src/net/remote/channelfiles.ts";

// loadSecure loads once per page, so one test asks it.
test("secure.wasm is fetched while wasm_exec.js is still loading, as the page preloaded them", async () => {
  const asked: { href: string; as: string }[] = [];
  let scriptIn = () => {};
  void loadSecure({
    script: (src) => {
      asked.push({ href: src, as: "script" });
      return new Promise<void>((r) => (scriptIn = r));
    },
    wasm: (src) => {
      asked.push({ href: src, as: "fetch" });
      return new Promise<Response>(() => {});
    },
  }).catch(() => {});
  await new Promise((r) => setTimeout(r, 10));
  const byHref = (a: { href: unknown }, b: { href: unknown }) => String(a.href).localeCompare(String(b.href));
  assert.deepEqual(asked.sort(byHref), [{ href: "/secure.wasm", as: "fetch" }, { href: "/wasm_exec.js", as: "script" }], "both before either arrives");
  // A preload the later request does not match is downloaded a second time,
  // megabytes on a phone.
  assert.deepEqual(channelPreloads.map((l) => ({ href: l.href, as: l.as })).sort(byHref), asked);
  assert.deepEqual(
    channelPreloads.map((l) => Object.keys(l).sort()),
    [
      ["as", "crossorigin", "href", "rel"],
      ["as", "href", "rel"],
    ],
    "fetch() is a CORS request, so its preload is one too; neither names a type",
  );
  assert.equal(channelPreloads.find((l) => l.as === "fetch")?.crossorigin, true);
  scriptIn();
});
