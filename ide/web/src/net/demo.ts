// Sample data for the fake host, for looking at the window with ?fake.
import { FakeHost } from "./fake.ts";

export function demoHost(): FakeHost {
  const host = new FakeHost();
  // Lets the browser console drive it: demo.disconnect(), demo.down = true.
  Object.assign(window, { demo: host });
  // As a remote device sees it (b-ide), and one that may only watch (b-view).
  const as = new URLSearchParams(location.search).get("fake");
  if (as === "view") host.role = "watch";
  if (as === "remote" || as === "view") host.remote = { ...host.remote, local: false };
  if (new URLSearchParams(location.search).get("fake") === "empty") return host;
  const p = host.addProject("orchard", "/home/me/code/orchard", {
    "db/schema.sql": "create table orders (id integer primary key);\n",
    "src/checkout/address.ts": "export function readAddress(form: FormData) {\n  return Object.fromEntries(form);\n}\n",
    "src/checkout/submit.ts":
      "import { readAddress } from './address';\n\n// Check the address before charging.\nexport async function submit(c: Cart) {\n  const address = readAddress(c.form);\n  if (!address) return 'missing';\n  return charge(c, address, 1);\n}\n",
    "package.json": '{\n  "name": "orchard"\n}\n',
  });
  host.addProject("ferry", "/home/me/code/ferry");
  host.branch = "address-form";
  host.ahead = 2;
  host.behind = 1;
  host.changes.set(p.id, [
    { path: "src/checkout/address.ts", index: " ", worktree: "M", conflict: false },
    { path: "src/checkout/submit.ts", index: " ", worktree: "M", conflict: false },
  ]);
  host.diffs.set(
    "src/checkout/address.ts",
    "@@ -1,3 +1,3 @@\n export function readAddress(form: FormData) {\n-  return null;\n+  return Object.fromEntries(form);\n }\n",
  );
  host.earlier = [{ conversationId: "c9", title: "Cart: sold out items", updatedAt: "2026-12-01T10:00:00Z" }];
  const a = host.addSession(p.id, "Validate the address before charging", {
    state: "waiting", waitingFor: "permission", tool: "Edit", filesTouched: ["src/checkout/submit.ts"],
  });
  const q = host.addSession(p.id, "Move addresses to their own table", { state: "waiting", waitingFor: "question" });
  const plan = host.addSession(p.id, "Retry button", { state: "waiting", waitingFor: "plan" });
  host.addSession(p.id, "Rollback every host", { state: "working", tool: "Bash", background: 2 });
  host.addSession(p.id, "Search filters in the address bar");
  host.output(a.termId!, "\r\n\x1b[33mDo you want to make this edit to submit.ts?\x1b[0m\r\n  1. Yes\r\n  2. No (esc)\r\n");
  host.usage = { statusLine: true, windows: [{ name: "seven_day", percent: 61 }], sessions: [{ id: a.id, costUsd: 3.05 }] };
  host.requests.push(
    {
      id: "r3", sessionId: q.id, kind: "question", toolName: "AskUserQuestion", openedAt: new Date().toISOString(), outcome: "open",
      toolInput: { questions: [{ question: "When should orders.address_json be dropped?", options: [{ label: "Next release" }, { label: "In 0042" }] }] },
    },
    {
      id: "r4", sessionId: plan.id, kind: "plan", toolName: "ExitPlanMode", openedAt: new Date().toISOString(), outcome: "open",
      toolInput: { plan: "Retry only the charge\n1. Add retryCharge route\n2. Button on the failed charge page\n3. Test that a paid order is not charged twice" },
    },
    {
      id: "r1", sessionId: a.id, kind: "permission", toolName: "Edit", openedAt: new Date().toISOString(), outcome: "open",
      toolInput: { file_path: p.root + "/src/checkout/submit.ts", old_string: "  if (!address) return 'missing';", new_string: "  if (!address.ok) {\n    throw new FieldError(address.field);\n  }" },
    },
    {
      id: "r2", sessionId: a.id, kind: "permission", toolName: "Read", openedAt: new Date().toISOString(), outcome: "open",
      toolInput: { file_path: "/home/me/code/shared/postcodes.json" },
    },
  );
  const device = (id: string, name: string, extra: object) => ({
    id, name, role: "owner" as const, addedBy: "shell", addedAt: "2026-12-01T10:00:00Z", fingerprint: id,
    safetyCode: ["11904", "55210", "38476", "02219", "85530", "64127", "90358", "11746"], ...extra,
  });
  host.push = {
    key: "k", self: "",
    devices: [
      { id: "d2", name: "Phone", kinds: { waiting: true, finished: false, error: true } },
      { id: "d1", name: "Work laptop", kinds: { waiting: false, finished: false, error: false } },
    ],
  };
  host.devices = [
    device("d1", "Work laptop", { connected: true }),
    device("d2", "Phone", { role: "watch", lastSeen: "2026-12-04T09:00:00Z" }),
    device("d3", "Client tablet", { role: "watch", pending: true }),
  ];
  host.worktrees.push({ path: "/home/me/code/orchard-db-move", branch: "db-move", dirty: 1 });
  host.audit = [
    { time: new Date().toISOString(), deviceId: "d1", action: "verify", target: "d2", outcome: "ok" },
    { time: "2026-12-03T10:15:00Z", deviceId: "", action: "refused", target: "d3", outcome: "watch_role" },
  ];
  host.keys = [{ name: "ANTHROPIC_API_KEY", projectId: p.id, masked: "sk-ant-…9fQ2" }];
  host.roles = [
    { id: "manager", name: "manager", model: "opus", maySpawn: true, briefing: "Plan and delegate" },
    { id: "worker", name: "worker", model: "sonnet", maySpawn: false, briefing: "One task, own worktree" },
  ];
  host.team = { helpers: [{ sessionId: host.sessions[2]!.id, parentId: a.id, name: "Rollback every host", state: "finished", finished: true, readByParent: false }], pending: [] };
  host.sessions[2]!.parentId = a.id;
  host.checks = {
    present: true, allowed: true, hash: "h", commit: "3f9c1a2", dirty: false,
    checks: [{ name: "unit tests", command: "npm test" }, { name: "type check", command: "npx tsc --noEmit" }],
    runs: [
      { projectId: p.id, commit: "3f9c1a2", name: "unit tests", command: "npm test", exit: 0, startedAt: "", logFile: "1" },
      { projectId: p.id, commit: "3f9c1a2", name: "type check", command: "npx tsc --noEmit", exit: 0, running: true, startedAt: "", logFile: "2" },
    ],
  };
  host.merge = { ...host.merge, blocked: "type check still running.", passed: 1, diff: ["@@ -1 +1 @@", "-old", "+new"].join("\n") };
  host.changes.get(p.id)!.push({ path: "src/checkout/repo.ts", index: "U", worktree: "U", conflict: true });
  host.files.get(p.id)!.set("src/checkout/repo.ts", {
    text: [
      "export async function findOrder(id: string) {",
      "<<<<<<< HEAD",
      "  return db.one('orders', { id, ...q?.filters });",
      "=======",
      "  return db.one('orders', { id, user_id: userId });",
      ">>>>>>> accounts",
      "}",
      "",
    ].join("\n"),
    version: 1,
  });
  return host;
}
