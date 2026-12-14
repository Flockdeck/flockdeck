// A desktop window over a long day: 30 sessions writing, their tabs opened
// and closed in turn, sessions waiting and working, the team and Sessions
// views shown and hidden, shells opened and closed, and sessions ending as
// new ones start. Once the window holds as many terminals as it keeps, each
// hour must leave it holding no more than before: listeners, subscriptions,
// intervals, terminals and what the stores keep.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { Shell } from "../src/app/Shell.tsx";
import { tabId } from "../src/app/layout.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { all } from "../src/term/held.ts";
import { keptHidden } from "../src/term/terminals.ts";
import type { Session } from "../../proto/ts/proto.ts";
import { mount, settled, until, window } from "./dom.ts";
import { holdings } from "./holdings.ts";

// LONG_DAY=1 runs 24 hours; otherwise 8, which find the same growth.
const hours = process.env.LONG_DAY === "1" ? 24 : 8;

test(`a window over ${hours} hours of 30 sessions holds no more than after its first few`, { timeout: 900000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "x\n" });
  let next = 0;
  const start = () => host.addSession(p.id, `Session ${next++}`, { state: "working" });
  const live: Session[] = Array.from({ length: 30 }, start);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  await until(() => app.state.conn.status === "connected" && app.state.sessions?.length === 30);
  const now = holdings(app);
  const terminals = () => all.get(app) ?? new Map();
  const doc = window.document;

  const hour = async (n: number) => {
    // Six sessions' tabs open in turn, and show their terminals.
    const shown = Array.from({ length: 6 }, (_, i) => live[(n * 6 + i) % live.length]!);
    for (const s of shown) await settled(() => app.open({ kind: "session", sessionId: s.id }));
    // Every session writes, the shown ones to their terminals.
    for (let line = 0; line < 40; line++) for (const s of live) host.output(s.termId!, `\x1b[36m*\x1b[0m hour ${n}, step ${line}: reading src/pkg/file${line}.go\r\n`);
    await settled();
    // Some wait for an answer, and work again.
    for (const s of live.slice(0, 5)) host.setSession(s.id, { state: n % 2 ? "waiting" : "working", waitingFor: n % 2 ? "question" : undefined });
    await settled();
    for (const tool of ["team", "sessions"] as const) {
      await settled(() => app.showTool(tool, false));
      await settled(() => app.hidePane(tool));
    }
    const shell = await app.openShell();
    await settled();
    if (shell) await app.closeShell(shell);
    for (const s of shown) await settled(() => app.close(tabId({ kind: "session", sessionId: s.id })));
    // Three sessions end and three start.
    for (const s of live.splice(0, 3)) await app.transport.call("sessions.end", { id: s.id });
    for (let i = 0; i < 3; i++) {
      const s = start();
      live.push(s);
      host.emit("session.changed", { ...s });
    }
    await settled();
    await new Promise((r) => setTimeout(r, 50));
    await settled();
  };

  const measure = () => ({
    ...Object.fromEntries(now()),
    terminals: terminals().size,
    "terminal elements": doc.querySelectorAll(".xterm").length,
    "listed sessions": app.state.sessions?.length ?? 0,
    tabs: app.state.layout.groups.reduce((n, g) => n + g.tabs.length, 0),
    "dock terminals": app.state.dockTerms.length,
    "page elements": doc.querySelectorAll("*").length,
  });

  // Six terminals are shown an hour and three sessions end: by the third the
  // window holds as many hidden terminals as it keeps. Sessions wait in odd
  // hours, with a notice and badges on screen, so both counts are taken after
  // one.
  const warm = 4;
  for (let n = 0; n < warm; n++) await hour(n);
  const first = measure();
  assert.equal(first.terminals, keptHidden);
  for (let n = warm; n < hours; n++) await hour(n);
  const last = measure();
  // Each terminal holds listeners of its own: with fewer held at the end, the
  // ones a view leaked would be hidden. After 6 or 7 hours there are fewer.
  assert.equal(last.terminals, keptHidden, "the last count holds as many terminals as the first");
  t.diagnostic(`after ${warm} hours: ${JSON.stringify(first)}`);
  t.diagnostic(`after ${hours}: ${JSON.stringify(last)}`);
  for (const [kind, n] of Object.entries(last)) {
    assert.ok(n <= (first[kind as keyof typeof first] ?? 0), `${kind}: ${first[kind as keyof typeof first]} after ${warm} hours, ${n} after ${hours}`);
  }
  // A terminal goes when its session ends.
  const running = new Set(live.map((s) => s.termId));
  for (const id of terminals().keys()) assert.ok(running.has(id), `the terminal of an ended session is held: ${id}`);
  assert.equal(app.state.sessions?.length, live.length);
});
