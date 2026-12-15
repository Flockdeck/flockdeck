// The conflict forecast where sessions are watched: on a session's row, in
// the status bar and on the phone, read once for the window.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { WorktreeList } from "../../proto/ts/proto.ts";
import { App } from "../src/app/ctx.ts";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { StatusBar } from "../src/app/StatusBar.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Roster } from "../src/phone/sessions/Roster.tsx";
import { SessionsTool } from "../src/sessions/Sessions.tsx";
import { sessionMenu } from "../src/sessions/actions.ts";
import { clashCount, Forecast } from "../src/trees/forecast.ts";
import { clashesOf, clashText } from "../src/trees/clashes.ts";
import { button, mount, settled, until } from "./dom.ts";

const list: WorktreeList = {
  order: [],
  worktrees: [
    { path: "/w/app", branch: "main", main: true },
    { path: "/w/login", branch: "fix-login" },
    { path: "/w/theme", branch: "theme" },
  ],
  overlaps: [
    { a: "/w/login", b: "/w/app", files: ["a.ts", "b.ts"], conflicts: ["a.ts", "b.ts"] },
    { a: "/w/login", b: "/w/theme", files: ["c.ts"], conflicts: ["c.ts"] },
    // Shared, but git merges it: not a predicted conflict.
    { a: "/w/theme", b: "/w/app", files: ["d.ts"] },
  ],
};

test("a tree's predicted conflicts name each other tree and count its files", () => {
  assert.equal(clashText(clashesOf(list, "/w/login")), "Predicted to conflict with main in 2 files and theme in 1 file.");
  // The project folder's sessions have no checkout of their own.
  assert.equal(clashText(clashesOf(list, "")), "Predicted to conflict with fix-login in 2 files.");
  assert.equal(clashText(clashesOf(list, "/w/theme")), "Predicted to conflict with fix-login in 1 file.");
  assert.deepEqual(clashesOf(list, "/w/other"), []);
  assert.equal(clashCount(list), 2);
});

test("the forecast is read one at a time, and changes to files ask at most once a gap", async () => {
  let calls = 0;
  let release = () => {};
  let now = 0;
  const f = new Forecast(
    {
      transport: { call: (async () => (calls++, await new Promise<void>((r) => (release = r)), list)) as never },
      watchOnly: () => false,
      machine: () => "the desk",
      repos: () => undefined,
    },
    1000,
    () => now,
  );
  const first = f.load("p");
  void f.load("p");
  void f.load("p");
  assert.equal(calls, 1, "a read under way is not doubled");
  release();
  await new Promise((r) => setTimeout(r, 0));
  assert.equal(calls, 2, "the reads asked for during it are one read after it");
  release();
  await first;
  assert.deepEqual(f.store.get().list, list);
  // A gap after the last read, files changing ask for one read.
  now = 1000;
  f.soon();
  f.soon();
  // Together with git's events, a burst of them reads once.
  f.changed("p");
  f.changed("p");
  await until(() => calls === 3);
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(calls, 3);
  release();
  f.dispose();
});

test("a read that fails keeps the forecast it had, with why, until one succeeds", async () => {
  let fail = false;
  const f = new Forecast(
    {
      transport: {
        call: (async () => {
          if (fail) throw new Error("git merge-tree: gave up after 20s");
          return list;
        }) as never,
      },
      watchOnly: () => false,
      machine: () => "the desk",
      repos: () => undefined,
    },
    0,
  );
  await f.load("p");
  fail = true;
  await f.load("p");
  assert.deepEqual(f.store.get().list, list, "the last forecast stays, not none");
  assert.match(f.store.get().error ?? "", /gave up/);
  fail = false;
  await f.load("p");
  assert.equal(f.store.get().error, undefined);
  f.dispose();
});

test("in a folder of repositories, a change reads again only the repositories whose trees it is in", async () => {
  const trees: Record<string, string[]> = { api: ["/w/api", "/w/api-topic"], web: ["/w/web"], "libs/db": ["/w/libs/db"] };
  const asked: string[] = [];
  let now = 0;
  const f = new Forecast(
    {
      transport: {
        call: (async (_m: string, p: { repo: string }) => {
          asked.push(p.repo);
          return { order: [], overlaps: [], worktrees: trees[p.repo]!.map((path, i) => ({ path, branch: p.repo + i, main: i === 0 })) };
        }) as never,
      },
      watchOnly: () => false,
      machine: () => "the desk",
      repos: () => Object.keys(trees),
    },
    1000,
    () => now,
  );
  await f.load("p");
  assert.deepEqual(asked.sort(), ["api", "libs/db", "web"]);
  assert.equal(f.store.get().list?.worktrees.length, 4);
  const reads = async (ask: () => void): Promise<string[]> => {
    asked.length = 0;
    now += 1000;
    ask();
    await new Promise((r) => setTimeout(r, 300));
    return asked.sort();
  };
  // A file in a worktree beside its repository, spelled as Windows does.
  assert.deepEqual(await reads(() => f.soon({ folders: ["\\W\\api-topic\\src\\a.ts"] })), ["api"]);
  assert.deepEqual(await reads(() => f.soon({ folders: ["/w/libs/db/x.sql", "/w/web/index.html"] })), ["libs/db", "web"]);
  assert.deepEqual(await reads(() => f.soon({ folders: ["/w/notes.md", "/w/apix/a"] })), [], "a file in no tree reads nothing");
  assert.deepEqual(await reads(() => f.changed("p", { repo: "web" })), ["web"]);
  assert.deepEqual(await reads(() => f.changed("p", { folders: ["/w/api-topic"] })), ["api"]);
  assert.deepEqual(await reads(() => f.soon()), ["api", "libs/db", "web"], "a change it cannot place reads them all");
  assert.equal(f.store.get().list?.worktrees.length, 4);
  f.dispose();
});

test("a session's row, the status bar and the phone show the forecast, and the row's menu opens Worktrees", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.worktrees.push({ path: "/work/login", branch: "fix-login" });
  host.overlaps = [{ a: "/work/login", b: "/work/orchard", files: ["a.txt"], conflicts: ["a.txt"] }];
  const mine = host.addSession(p.id, "Login", { checkout: "/work/login" });
  host.addSession(p.id, "Docs", { checkout: "/work/docs" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {}), h(StatusBar, {}), h(Roster, { onOpen: () => {}, onBranch: () => {}, onStart: () => {}, onTeam: () => {} })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".forecast-mark"));
  const rows = [...view.root.querySelectorAll<HTMLElement>(".session-row")];
  const marked = rows.filter((r) => r.querySelector(".forecast-mark"));
  assert.equal(marked.length, 1);
  // Part of the row's text, so a screen reader hears it with the session.
  assert.match(marked[0]!.textContent!, /Login.*Predicted to conflict with main in 1 file\./);
  assert.match(view.root.querySelector(".statusbar")!.textContent!, /1 predicted conflict/);
  // The phone lists the sessions in its own order: Login's row, wherever it is.
  const login = [...view.root.querySelectorAll(".phone-row")].find((r) => r.textContent!.includes("Login"))!;
  assert.match(login.parentElement!.textContent!, /Predicted to conflict with main in 1 file\./);
  const item = sessionMenu(app, app.state.sessions!.find((s) => s.id === mine.id)!).find((m) => m.label === "Show the conflict forecast")!;
  await settled(() => item.run());
  assert.equal(app.activeTab()?.kind, "trees");
  // The row, the status bar and the phone share the window's one read.
  assert.equal(host.calls.filter((c) => c.method === "vcs.worktrees.list").length, 1);
});

test("the status bar counts the worktrees Flockdeck made that no session runs in any more, and opens Worktrees", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", { "a.txt": "a" });
  host.worktrees.push(
    { path: "/work/login", branch: "fix-login", made: true },
    { path: "/work/left", branch: "gave-up", made: true, ahead: 2 },
    { path: "/work/done", branch: "landed", made: true, merged: true },
    { path: "/work/mine", branch: "by-hand" },
  );
  host.addSession(p.id, "Login", { checkout: "/work/login", state: "idle" });
  host.addSession(p.id, "Gone", { checkout: "/work/left", state: "exited" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(StatusBar, {})));
  t.after(() => view.unmount());
  // Not the one a session runs in, nor the one made by hand.
  await until(() => /2 worktrees with no session/.test(view.root.querySelector(".statusbar")!.textContent!));
  await settled(() => button(view.root, "2 worktrees with no session").click());
  assert.equal(app.activeTab()?.kind, "trees");
});
