import { test } from "node:test";
import assert from "node:assert/strict";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Controller } from "../src/app/controller.ts";

const settle = (ms = 20) => new Promise<void>((r) => setTimeout(r, ms));

test("the offline notice says whether the relay refused this machine", async () => {
  const host = new FakeHost();
  const t = createClient(host.connect, { backoff: [0.01] });
  const app = new Controller(t);
  await settle();
  for (const [message, want] of [["unreachable", "unreachable"], ["refused", "refused"], ["", undefined]] as const) {
    host.emit("host.notice", { kind: "offline", message });
    await settle();
    assert.equal(app.state.relayDown, want);
  }
  app.dispose();
  t.close();
});
