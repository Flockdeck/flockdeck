// What a view reads from the host: late replies, failures and skipping.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { useLoad, type Loaded, type LoadOptions } from "../src/app/load.ts";
import type { ShownPage } from "../src/app/reads.ts";
import { pollWhileShown } from "../src/app/viewreads.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { HostError } from "../src/net/transport.ts";
import { deferred, type Deferred } from "./deferred.ts";
import { mount, settled } from "./dom.ts";

/** A connected window, and a view whose reads are whatever read returns. */
async function view(read: () => Promise<string>, options?: LoadOptions) {
  const app = deskController(createClient(new FakeHost().connect), memoryStorage());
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

test("a value put in while a read is out is kept when the read's older answer comes", async (t) => {
  const replies: Deferred<string>[] = [];
  const v = await view(() => {
    const reply = deferred<string>();
    replies.push(reply);
    return reply.promise;
  });
  t.after(v.close);
  // As an event does, after the read was asked and before it is answered.
  await settled(() => v.seen().set("from the event"));
  await settled(() => replies[0]!.resolve("from the read"));
  assert.equal(v.seen().value, "from the event");
  assert.equal(v.seen().slow, false);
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
  assert.equal(v.seen().error, `Something went wrong on ${v.app.machine}. Try again. If it happens again, the Flockdeck log, under Settings, Help and logs, has error disk full`);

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

test("a poll reads nothing while the page is hidden, and reads at once when it is shown again", () => {
  const listeners = new Set<() => void>();
  const page: ShownPage & { show(state: string): void } = {
    visibilityState: "visible",
    addEventListener: (_, l) => void listeners.add(l),
    removeEventListener: (_, l) => void listeners.delete(l),
    show(state) {
      this.visibilityState = state;
      listeners.forEach((l) => l());
    },
  };
  let ticks: (() => void) | undefined;
  const timer = (_ms: number, tick: () => void) => {
    ticks = tick;
    return () => void (ticks = undefined);
  };
  let reads = 0;
  const stop = pollWhileShown(page, () => reads++, 2000, timer);
  assert.equal(reads, 1, "reads at once");
  ticks?.();
  assert.equal(reads, 2);
  page.show("hidden");
  assert.equal(ticks, undefined, "hidden, the timer is stopped");
  page.show("visible");
  assert.equal(reads, 3, "shown again, reads at once");
  stop();
  assert.equal(ticks, undefined);
  assert.equal(listeners.size, 0, "stopping lets go of the page");
});
