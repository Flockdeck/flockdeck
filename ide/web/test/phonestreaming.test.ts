// The phone while 10 sessions stream: each in turn changes its tool and
// writes to its terminal. Counts are of component renders, which do not
// depend on the machine; a phone pays more for each.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { Helper, Session } from "../../proto/ts/proto.ts";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { PhoneShell } from "../src/phone/app/PhoneShell.tsx";
import { mount, settled, until, window } from "./dom.ts";
import { measureAsync } from "./renders.ts";
const tools = ["Read", "Edit", "Bash", "Grep"];
const rounds = 20;

async function streaming(t: { after(f: () => unknown): void }) {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "x\n" });
  const lead = host.addSession(p.id, "Lead", { state: "working" });
  const sessions: Session[] = [lead];
  for (let i = 1; i < 10; i++) sessions.push(host.addSession(p.id, `Session ${i}`, { state: "working", ...(i <= 4 && { parentId: lead.id }) }));
  const helper = (s: Session): Helper => ({ sessionId: s.id, parentId: lead.id, name: s.name, state: "working", finished: false, readByParent: true });
  host.team = { helpers: sessions.slice(1, 5).map(helper), pending: [] };
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  await until(() => app.state.conn.status === "connected" && app.state.sessions?.length === 10);
  const tool = (s: Session, r: number) => tools[(r + sessions.indexOf(s)) % tools.length]!;
  const round = async (r: number) => {
    for (const s of sessions) {
      host.setSession(s.id, { tool: tool(s, r) });
      await settled();
      host.output(s.termId!, `\x1b[36m*\x1b[0m round ${r}: reading src/pkg/file${r}.go\r\n`);
      await settled();
    }
  };
  const stream = (what: string) =>
    measureAsync(`phone, ${what}: ${rounds} rounds of 10 sessions changing their tool and writing`, async () => {
      for (let r = 1; r <= rounds; r++) await round(r);
    });
  const row = (start: string) => [...view.root.querySelectorAll<HTMLElement>(".phone-row")].find((b) => b.textContent!.startsWith(start));
  return { host, app, view, sessions, tool, round, stream, row };
}

test("on the phone, sessions at work redraw their own rows of the list, not the list's rows", { timeout: 120000 }, async (t) => {
  const { sessions, tool, round, stream, row } = await streaming(t);
  await until(() => !!row("Lead"));
  await round(0);
  const streamed = await stream("the session list");
  assert.equal(streamed.get("RosterRow"), rounds * sessions.length, "each change redraws its session's row once");
  assert.equal(streamed.get("PhoneShell") ?? 0, 0, "the shell is not drawn again for a session's event");
  // Each row still says what its session is doing now.
  for (const s of sessions) assert.match(row(s.name)!.textContent!, new RegExp(tool(s, rounds)));
});

test("on the phone, a session's screen is drawn again for its own session's changes only", { timeout: 120000 }, async (t) => {
  const { view, round, stream, row } = await streaming(t);
  await until(() => !!row("Lead"));
  await settled(() => row("Lead")!.click());
  await until(() => !!view.root.querySelector(".xterm"));
  await round(0);
  const streamed = await stream("a session's screen");
  for (const c of ["PhoneShell", "PhoneTerminal"]) assert.equal(streamed.get(c), rounds, `${c} is drawn once a round, when Lead changes`);
});

test("on the phone, Team redraws the row of the node that changed", { timeout: 120000 }, async (t) => {
  const { sessions, tool, round, stream, row } = await streaming(t);
  await until(() => !!row("Team:"));
  await settled(() => row("Team:")!.click());
  await until(() => !!row("Session 4"));
  await round(0);
  const streamed = await stream("Team");
  // Five sessions are in the team, each changing its tool once a round.
  assert.equal(streamed.get("Team"), 5 * rounds, "drawn for a team node's change, not for the other five sessions'");
  assert.equal(streamed.get("TeamRow"), 5 * rounds, "and only the changed node's row");
  for (const s of sessions.slice(0, 5)) assert.match(row(s.name)!.textContent!, new RegExp(tool(s, rounds)));
});
