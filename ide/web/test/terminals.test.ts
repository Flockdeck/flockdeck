// What a terminal does when the connection under it changes.
import { test } from "node:test";
import assert from "node:assert/strict";
import { nextEpoch, onConnection } from "../src/app/ctx.ts";
import type { ConnectionState } from "../src/net/transport.ts";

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
