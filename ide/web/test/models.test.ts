import { test } from "node:test";
import assert from "node:assert/strict";
import { sideBySide } from "../src/changes/diff.ts";
import { branchError, crumbPath, nextSessionBranch, imageError, needsLine, nextWaiting, processLine, stateLine, uploadName, waitingText } from "../src/sessions/model.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { deskController } from "./deskapp.ts";
import { fileKey } from "../src/files/buffers.ts";
import type { Session } from "../../proto/ts/proto.ts";

test("a diff pairs removed and added lines", () => {
  const rows = sideBySide("diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -5,3 +5,4 @@\n same\n-old\n+new\n+more\n end\n");
  assert.deepEqual(rows.slice(1).map((r) => [r.left?.line, r.right?.line, r.left?.changed ?? r.right?.changed]),
    [[5, 5, false], [6, 6, true], [undefined, 7, true], [7, 8, false]]);
});

const s = (id: string, state: Session["state"], since: string, extra: Partial<Session> = {}) =>
  ({ id, state, stateSince: since, background: 0, ...extra }) as Session;

// The one that has waited longest first, as the phone's Needs you lists them.
test("waiting sessions are walked oldest first, round and back", () => {
  const list = [s("a", "waiting", "2026-01-01"), s("b", "idle", "2026-01-03"), s("c", "waiting", "2026-01-02")];
  assert.equal(nextWaiting(list, undefined, 1)?.id, "a");
  assert.equal(nextWaiting(list, "a", 1)?.id, "c");
  assert.equal(nextWaiting(list, "c", 1)?.id, "a");
  assert.equal(nextWaiting(list, "a", -1)?.id, "c");
  assert.equal(nextWaiting([], "c", 1), undefined);
  assert.equal(stateLine(s("a", "working", "", { tool: "Bash", background: 2 })), "working: Bash, 2 in background");
  assert.equal(stateLine(s("a", "waiting", "", { waitingFor: "question" })), "waiting: question");
  // A session whose helper the user is asked to start waits on the user.
  const asking = s("a", "waiting", "", { waitingFor: "spawn", tool: "mcp__flockdeck__spawn" });
  assert.equal(stateLine(asking), "waiting: start a helper");
  assert.equal(needsLine(asking), "Wants to start a helper");
  assert.equal(nextWaiting([asking], undefined, 1)?.id, "a");
  // One held at a question in its pane before it starts.
  assert.equal(needsLine(s("a", "waiting", "", { waitingFor: "startup" })), "Asks something in its pane before it starts");
});

test("a notice says what a waiting session needs, in words, as its row does", () => {
  const w = (extra: Partial<Session>) => ({ ...s("a", "waiting", ""), name: "Fixes", ...extra }) as Session;
  assert.equal(waitingText(w({ waitingFor: "question", tool: "AskUserQuestion" })), "Fixes asked a question");
  assert.equal(waitingText(w({ waitingFor: "plan", tool: "ExitPlanMode" })), "Fixes wants a plan approved");
  assert.equal(waitingText(w({ waitingFor: "permission", tool: "Bash" })), "Fixes wants to use Bash");
  assert.equal(waitingText(w({ waitingFor: "spawn", tool: "mcp__flockdeck__spawn" })), "Fixes wants to start a helper");
  assert.equal(waitingText(w({})), "Fixes is waiting");
});

test("ending a session closes its tabs, and a folder outside git is said to be one", async () => {
  const x = await window();
  const s = x.host.addSession(x.a.id, "one");
  await x.app.loadSessions();
  x.app.openSession(s.id);
  await x.app.transport.call("sessions.end", { id: s.id });
  await x.settle();
  assert.equal(x.app.state.layout.groups.flatMap((g) => g.tabs).length, 0);
  x.host.notGit = true;
  await x.app.refreshStatus();
  assert.equal(x.app.state.status, "nogit");
  assert.equal(processLine({ id: "a", processes: 1, memory: 412 << 20, cpuPercent: 14.2 }), "CPU 14%, memory 412 MB, 1 process");
  x.app.dispose();
});

test("branch names and images are checked before they are sent", () => {
  assert.equal(branchError("retry-button", ["main"]), undefined);
  assert.equal(branchError("main", ["main"]), "A branch with this name already exists");
  for (const bad of ["-x", "a b", "a..b", "x.lock", "a/", "/a", "a//b", "@", "a~1"]) assert.ok(branchError(bad, []), bad);
  // A new worktree is offered the first session-n no branch has.
  assert.equal(nextSessionBranch(["main"]), "session-1");
  assert.equal(nextSessionBranch(["main", "session-1", "session-3", "session-2"]), "session-4");
  assert.equal(nextSessionBranch(["session-2"]), "session-1");
  assert.ok(imageError({ name: "photo.heic", type: "image/heic", size: 1 }, 10 << 20));
  assert.equal(imageError({ name: "a.png", type: "image/png", size: 1 }, 10 << 20), undefined);
  // The host goes by the name, so an image is named by its type: a JPEG named
  // .jfif, as Windows saves one, or an iPhone photo still named .HEIC once it
  // became JPEG, was refused as not an image.
  assert.equal(uploadName({ name: "cat.jfif", type: "image/jpeg" }), "cat.jpg");
  assert.equal(uploadName({ name: "IMG_0001.HEIC", type: "image/jpeg" }), "IMG_0001.jpg");
  assert.equal(uploadName({ name: "", type: "image/png" }), "image.png");
  assert.equal(uploadName({ name: "shot.JPEG", type: "image/jpeg" }), "shot.JPEG");
  assert.equal(uploadName({ name: "a.png", type: "image/png" }), "a.png");
});

async function window() {
  const host = new FakeHost();
  const a = host.addProject("orchard", "/o", { "src/a.ts": "a" });
  const b = host.addProject("ferry", "/f");
  const app = deskController(createClient(host.connect, { backoff: [0.01] }));
  const settle = () => new Promise((r) => setTimeout(r, 20));
  await settle();
  return { host, a, b, app, settle };
}

test("the window loads the projects and sessions, and reads them again after a drop", async () => {
  const x = await window();
  assert.equal(x.app.project?.name, "orchard");
  assert.equal(x.app.state.status && typeof x.app.state.status, "object");
  x.host.disconnect();
  x.host.addSession(x.a.id, "made while away");
  await Promise.resolve();
  await x.settle();
  await x.settle();
  assert.equal(x.app.state.conn.status, "connected");
  assert.equal(x.app.state.sessions?.length, 1);
  x.app.dispose();
});

test("a session that starts waiting off screen raises a notice, one on screen does not", async () => {
  const x = await window();
  const s1 = x.host.addSession(x.a.id, "one");
  const s2 = x.host.addSession(x.a.id, "two");
  await x.app.loadSessions();
  x.app.openSession(s1.id);
  x.host.setSession(s1.id, { state: "waiting", tool: "Edit" });
  await x.settle();
  assert.equal(x.app.state.toast?.text, undefined);
  x.host.setSession(s2.id, { state: "waiting", tool: "Edit" });
  await x.settle();
  assert.equal(x.app.state.toast?.sessionId, s2.id);
  x.app.dispose();
});

test("switching project or closing a tab asks before unsaved text is dropped", async () => {
  const x = await window();
  x.app.openFile("src/a.ts");
  const key = fileKey({ projectId: x.a.id, checkout: "", path: "src/a.ts" });
  await x.app.buffers.open({ projectId: x.a.id, checkout: "", path: "src/a.ts" });
  x.app.buffers.edit(key, "changed");
  x.app.switchProject(x.b.id);
  assert.equal(x.app.state.projectId, x.a.id);
  assert.equal(x.app.state.dialog?.kind, "unsaved");
  x.app.store.set({ dialog: undefined });
  x.app.close("file::src/a.ts");
  assert.equal(x.app.state.dialog?.kind, "unsaved");
  assert.equal(x.app.buffers.get(key)?.text, "changed");
  x.app.dispose();
});

test("a reloaded window finds the shells the host still holds", async () => {
  const x = await window();
  await x.app.toggleDock();
  const shell = x.app.state.dockTerms[0]!;
  x.app.dispose();
  x.app.transport.close();
  const again = deskController(createClient(x.host.connect, { backoff: [0.01] }));
  await x.settle();
  await x.settle();
  assert.deepEqual(again.state.dockTerms.map((t) => t.id), [shell.id]);
  assert.equal(again.state.dockActive, shell.id);
  again.dispose();
  again.transport.close();
});

test("a breadcrumb names the worktree a file is from", () => {
  const project = { name: "demo", root: "C:\\src\\demo" };
  assert.equal(crumbPath(project, "C:\\src\\demo-fix", "a/b.txt"), "demo / demo-fix / a / b.txt");
  for (const own of ["", project.root]) assert.equal(crumbPath(project, own, "b.txt"), "demo / b.txt");
});
