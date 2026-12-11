// A terminal: what it does when the connection under it changes, while its
// replay is written, and once its font has loaded.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { nextEpoch, onConnection } from "../src/app/ctx.ts";
import type { ConnectionState } from "../src/net/transport.ts";
import { remeasureWhenLoaded } from "../src/term/fonts.ts";
import { replayGate } from "../src/term/replay.ts";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { terminal } from "../src/term/terminals.ts";
import { all } from "../src/term/held.ts";
import { until, window } from "./dom.ts";

after(() => window.happyDOM.close());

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

test("attaching again on a replaced socket draws the screen once, with no output from before the replay left over", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "working" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.conn.status === "connected");
  const held = terminal(app, s.termId!, "claude");
  await new Promise<void>((r) => held.onReady(r));
  const lines = () => {
    const b = held.term.buffer.active;
    return Array.from({ length: b.length }, (_, i) => b.getLine(i)!.translateToString(true)).filter((l) => l);
  };
  // The replay and new output still waiting in xterm when the socket is replaced.
  host.output(s.termId!, "one\r\n");
  await until(() => true);
  all.get(app)!.get(s.termId!)!.reattach();
  await until(() => lines().includes("> one"));
  await new Promise((r) => setTimeout(r, 50));
  assert.deepEqual(lines(), ["claude: Moves", "> one"]);
});
