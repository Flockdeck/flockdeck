// What a view reads from the host: late replies, failures and skipping.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { useLoad, type Loaded, type LoadOptions } from "../src/app/load.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { HostError } from "../src/net/transport.ts";
import { deferred, type Deferred } from "./deferred.ts";
import { mount, settled, window } from "./dom.ts";

after(() => window.happyDOM.close());

/** A connected window, and a view whose reads are whatever read returns. */
async function view(read: () => Promise<string>, options?: LoadOptions) {
  const app = new Controller(createClient(new FakeHost().connect), memoryStorage());
  await settled();
  const seen: { now?: Loaded<string> } = {};
  function Probe() {
    seen.now = useLoad(read, [], options);
    return null;
  }
  const shown = await mount(h(App.Provider, { value: app }, h(Probe, null)));
  await settled();
  const close = async () => {
    await shown.unmount();
    app.dispose();
  };
  return { app, seen: () => seen.now!, close };
}

test("a reply to an earlier read that comes after a later one's is dropped", async (t) => {
  const replies: Deferred<string>[] = [];
  const v = await view(() => {
    const reply = deferred<string>();
    replies.push(reply);
    return reply.promise;
  });
  t.after(v.close);
  await settled(() => void v.seen().again());
  assert.equal(replies.length, 2);
  await settled(() => replies[1]!.resolve("newer"));
  await settled(() => replies[0]!.resolve("older"));
  assert.equal(v.seen().value, "newer");
});

test("a failed read keeps the value and says why, and the next read that works clears the error", async (t) => {
  let next: () => Promise<string> = async () => "first";
  const v = await view(() => next());
  t.after(v.close);
  assert.equal(v.seen().value, "first");

  next = async () => {
    throw new HostError("internal", "panic in handler", "disk full");
  };
  await settled(() => v.seen().again());
  assert.equal(v.seen().value, "first");
  assert.equal(v.seen().error, `Something went wrong on ${v.app.machine} (disk full)`);

  next = async () => "second";
  await settled(() => v.seen().again());
  assert.deepEqual([v.seen().value, v.seen().error], ["second", undefined]);
});

test("a skipped view reads nothing", async (t) => {
  let reads = 0;
  const v = await view(async () => String(++reads), { skip: true });
  t.after(v.close);
  assert.equal(reads, 0);
  assert.equal(v.seen().value, undefined);
});
