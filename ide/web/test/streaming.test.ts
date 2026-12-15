// The desk window while 10 sessions stream: each in turn changes its tool and
// writes to its terminal, as sessions at work do. Counts are of component
// renders, which do not depend on the machine; the times printed are for
// reading, not asserted.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { Shell } from "../src/app/Shell.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import type { Helper, Session } from "../../proto/ts/proto.ts";
import { mount, settled, until, window } from "./dom.ts";
import { measureAsync } from "./renders.ts";

const tools = ["Read", "Edit", "Bash", "Grep"];
const rounds = 20;

async function streaming(t: { after(f: () => unknown): void }) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "x\n" });
  const lead = host.addSession(p.id, "Lead", { state: "working" });
  const sessions: Session[] = [lead];
  for (let i = 1; i < 10; i++) sessions.push(host.addSession(p.id, `Session ${i}`, { state: "working", ...(i <= 4 && { parentId: lead.id }) }));
  const helper = (s: Session): Helper => ({ sessionId: s.id, parentId: lead.id, name: s.name, state: "working", finished: false, readByParent: true });
  host.team = { helpers: sessions.slice(1, 5).map(helper), pending: [] };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  await until(() => app.state.conn.status === "connected" && app.state.sessions?.length === 10);
  await settled(() => app.switchProject(p.id));
  const tool = (s: Session, r: number) => tools[(r + sessions.indexOf(s)) % tools.length]!;
  // One round: every session in turn changes its tool and writes a line,
  // each at its own moment.
  const round = async (r: number) => {
    for (const s of sessions) {
      host.setSession(s.id, { tool: tool(s, r) });
      await settled();
      host.output(s.termId!, `\x1b[36m*\x1b[0m round ${r}: reading src/pkg/file${r}.go\r\n`);
      await settled();
    }
  };
  const stream = () =>
    measureAsync(`${rounds} rounds of 10 sessions changing their tool and writing`, async () => {
      for (let r = 1; r <= rounds; r++) await round(r);
    });
  return { host, p, app, view, sessions, tool, round, stream };
}

test("sessions at work redraw their own rows of the Sessions list, not the list", { timeout: 120000 }, async (t) => {
  const { app, view, sessions, tool, round, stream } = await streaming(t);
  await settled(() => app.showTool("sessions", false));
  await settled(() => app.open({ kind: "session", sessionId: sessions[0]!.id }));
  await round(0);
  const streamed = await stream();
  assert.equal(streamed.get("SessionsTool") ?? 0, 0, "no tool change redraws the list around the rows");
  assert.equal(streamed.get("SessionRow"), rounds * sessions.length, "each change redraws its session's row once");
  // Each row still shows its session's latest tool.
  const line = (s: Session) => view.root.querySelector(`.session-row[data-key="${s.id}"]`)?.textContent ?? "";
  for (const s of sessions) assert.match(line(s), new RegExp(`working: ${tool(s, rounds)}`));
  // A search reads the tool, so the list follows it while one is typed.
  const field = view.root.querySelector<HTMLInputElement>(".session-filter input")!;
  await settled(() => {
    field.value = tool(sessions[0]!, rounds);
    field.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  const listed = () => [...view.root.querySelectorAll<HTMLElement>(".session-row")].map((r) => r.dataset.key).sort();
  const using = (r: number) => sessions.filter((s) => tool(s, r) === field.value).map((s) => s.id).sort();
  assert.deepEqual(listed(), using(rounds));
  await round(rounds + 1);
  assert.notDeepEqual(using(rounds + 1), using(rounds));
  assert.deepEqual(listed(), using(rounds + 1), "the sessions now using the tool searched for are listed");
});

test("the Team views redraw when a node changes, and not for other events", { timeout: 120000 }, async (t) => {
  const { app, host, p, round, stream } = await streaming(t);
  await settled(() => app.showTool("team", false));
  await settled(() => app.open({ kind: "team" }));
  await round(0);
  const streamed = await stream();
  // Five sessions are in the team, each changing its tool once a round.
  for (const view of ["TeamTab", "TeamTool"]) assert.ok((streamed.get(view) ?? 0) <= 5 * rounds, `${view} drawn ${streamed.get(view)} times for ${5 * rounds} changes to its nodes`);
  const other = await measureAsync("10 usage changes and 10 files changed", async () => {
    for (let i = 0; i < 10; i++) {
      await settled(() => host.emit("usage.changed", { ...app.state.usage!, sessions: [] }));
      await settled(() => host.touch(p.id, "a.ts", `x${i}\n`));
    }
  });
  for (const view of ["TeamTab", "TeamTool"]) assert.equal(other.get(view) ?? 0, 0, `${view} drawn for events none of its nodes shows`);
});
