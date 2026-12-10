// A terminal: what it does when the connection under it changes, while its
// replay is written, and once its font has loaded.
import { test } from "node:test";
import assert from "node:assert/strict";
import { nextEpoch, onConnection } from "../src/app/ctx.ts";
import type { ConnectionState } from "../src/net/transport.ts";
import { remeasureWhenLoaded } from "../src/term/fonts.ts";
import { replayGate } from "../src/term/replay.ts";

const connected = (): ConnectionState => ({ status: "connected", hello: {} as never });
const away: ConnectionState = { status: "disconnected", attempt: 1, lastSeen: undefined, retryAt: new Date() };

test("a socket replaced while connected attaches the terminals again in place", () => {
  assert.equal(onConnection("connected", "connected"), "reattach");
  assert.equal(onConnection("disconnected", "connected"), "clear");
  assert.equal(onConnection("connecting", "connected"), "clear");
  assert.equal(onConnection("connected", "disconnected"), undefined);
  // The view is drawn again only after the window was away.
  assert.equal(nextEpoch(3, connected(), connected()), 3);
  assert.equal(nextEpoch(3, away, connected()), 4);
  assert.equal(nextEpoch(3, connected(), away), 3);
});

test("input stays held until the whole replay is written", () => {
  const gate = replayGate(100);
  gate.written(64);
  assert.ok(gate.replaying);
  gate.written(36);
  assert.ok(!gate.replaying);
  assert.ok(!replayGate(0).replaying);
});

test("a terminal is measured again once its font has loaded", async () => {
  const set: string[] = [];
  let family = '"Red Hat Mono", Consolas, monospace';
  const options = {
    fontSize: 12.5,
    get fontFamily() {
      return family;
    },
    set fontFamily(v: string) {
      set.push((family = v));
    },
  };
  let loaded = () => {};
  const asked: string[] = [];
  const done = remeasureWhenLoaded({ load: (f) => (asked.push(f), new Promise<void>((r) => (loaded = r))) }, options);
  assert.deepEqual(asked, ['12.5px "Red Hat Mono", Consolas, monospace']);
  assert.deepEqual(set, []);
  loaded();
  await done;
  // xterm ignores an option set to what it already is.
  assert.deepEqual(set, ["monospace", '"Red Hat Mono", Consolas, monospace']);
});
