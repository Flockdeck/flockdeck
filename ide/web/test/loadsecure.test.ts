// The remote client fetches its channel code before anything shows. Its two
// files are asked for at once, not one after the other.
import { test } from "node:test";
import assert from "node:assert/strict";
import { loadSecure } from "../src/net/remote/secure.ts";

test("secure.wasm is fetched while wasm_exec.js is still loading", async () => {
  const asked: string[] = [];
  let scriptIn = () => {};
  void loadSecure({
    script: (src) => {
      asked.push(src);
      return new Promise<void>((r) => (scriptIn = r));
    },
    wasm: () => {
      asked.push("/secure.wasm");
      return new Promise<Response>(() => {});
    },
  }).catch(() => {});
  await new Promise((r) => setTimeout(r, 10));
  assert.deepEqual(asked.sort(), ["/secure.wasm", "/wasm_exec.js"], "both before either arrives");
  scriptIn();
});
