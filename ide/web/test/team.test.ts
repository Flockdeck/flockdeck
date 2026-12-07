import { test } from "node:test";
import assert from "node:assert/strict";
import type { Helper, Session } from "../../proto/ts/proto.ts";
import { nodeLine, tree } from "../src/team/model.ts";

const session = (id: string, patch: Partial<Session> = {}) => ({ id, projectId: "p", name: id, state: "idle", ...patch }) as Session;
const helper = (sessionId: string, parentId: string, patch: Partial<Helper> = {}): Helper => ({ sessionId, parentId, name: sessionId, state: "working", finished: false, readByParent: false, ...patch });

test("the team tree follows who started whom", () => {
  const sessions = [session("lead"), session("a", { parentId: "lead" }), session("alone"), session("b", { parentId: "a" })];
  const helpers = [helper("a", "lead", { finished: true }), helper("b", "a"), helper("gone", "lead", { finished: true, readByParent: true })];
  const nodes = tree(sessions, helpers, "p");
  assert.deepEqual(nodes.map((n) => [n.id, n.depth]), [["lead", 0], ["a", 1], ["b", 2], ["gone", 1]]);
  assert.equal(nodeLine(nodes[0]!, "manager"), "manager, 1 result waiting to be read");
  assert.equal(nodeLine(nodes[3]!, undefined), "finished");
  assert.equal(nodes[3]!.open, false);
  assert.deepEqual(tree(sessions, helpers, "other"), []);
});
