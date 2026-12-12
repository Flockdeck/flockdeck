// A button's action: busy while it runs, and why it failed.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { useAction, type Action } from "../src/app/action.ts";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { HostError } from "../src/net/transport.ts";
import { deferred } from "./deferred.ts";
import { mount, settled, window } from "./dom.ts";

after(() => window.happyDOM.close());

async function view(describe?: (e: unknown) => string) {
  const app = new Controller(createClient(new FakeHost().connect), memoryStorage());
  await settled();
  const seen: { now?: Action<true> } = {};
  function Probe() {
    seen.now = useAction(describe);
    return null;
  }
  const shown = await mount(h(App.Provider, { value: app }, h(Probe, null)));
  const close = async () => {
    await shown.unmount();
    app.dispose();
  };
  return { app, seen: () => seen.now!, close };
}

test("an action is busy until it ends, worked or not, and its error clears when it runs again", async (t) => {
  const v = await view();
  t.after(v.close);
  const failing = deferred<void>();
  let ran!: Promise<boolean>;
  await settled(() => {
    ran = v.seen().run(() => failing.promise);
  });
  assert.equal(v.seen().busy, true);
  await settled(() => failing.reject(new HostError("forbidden", "role watch may not call vcs.commit")));
  assert.equal(await ran, false);
  assert.deepEqual([v.seen().busy, v.seen().error], [undefined, "Only an Owner device can do this"]);

  const working = deferred<void>();
  await settled(() => {
    ran = v.seen().run(() => working.promise);
  });
  assert.deepEqual([v.seen().busy, v.seen().error], [true, undefined]);
  await settled(() => working.resolve());
  assert.equal(await ran, true);
  assert.equal(v.seen().busy, undefined);
});

test("a view that words failures itself keeps its own text", async (t) => {
  const v = await view((e) => `said: ${(e as Error).message}`);
  t.after(v.close);
  await settled(async () => {
    await v.seen().run(() => Promise.reject(new HostError("forbidden", "role watch may not call vcs.commit")));
  });
  assert.equal(v.seen().error, "said: role watch may not call vcs.commit");
});

test("an attempted action's failure is said by the window, not kept by the view", async (t) => {
  const v = await view();
  t.after(v.close);
  let ok!: boolean;
  await settled(async () => {
    ok = await v.seen().attempt(async () => {
      throw new Error("No such branch");
    });
  });
  assert.equal(ok, false);
  assert.equal(v.app.state.toast?.text, "No such branch");
  assert.deepEqual([v.seen().busy, v.seen().error], [undefined, undefined]);
});
