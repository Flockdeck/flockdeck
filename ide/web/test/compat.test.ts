// The window against a host of each recent minor version: a phone or browser
// may be newer than the desktop it reaches. Each flow works on every host, by
// the newer way where the host has it and the older way where it does not
// (ide/proto/frame.go lists what each minor added).
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { hostHas, whyHostCannot } from "../src/app/hostcaps.ts";
import { App } from "../src/app/ctx.ts";
import { useFileNames, type FileNames } from "../src/search/names.ts";
import { startOrAsk } from "../src/sessions/memory.ts";
import { Minor } from "../../proto/ts/proto.ts";
import { button, mount, settled, until } from "./dom.ts";
import { ChangesTool } from "../src/changes/Changes.tsx";
import { Dialogs } from "../src/app/Overlays.tsx";
import { shelve } from "../src/changes/Shelf.tsx";
import { followTeam } from "../src/team/state.ts";
import { nodeLine, tree } from "../src/team/model.ts";
import type { Helper, Session, TeamState } from "../../proto/ts/proto.ts";

const minors = [3, 4, 5, 6, Minor];

async function windowOn(t: { after(f: () => unknown): void }, minor: number) {
  const host = new FakeHost();
  host.minor = minor;
  const p = host.addProject("orchard", "/o", { "src/Controller.ts": "", "src/model.go": "" });
  host.addSession(p.id, "First");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.conn.status === "connected" && !!app.state.sessions);
  await settled(() => app.switchProject(p.id));
  return { host, app, project: p };
}

for (const minor of minors) {
  test(`minor ${minor}: the window connects, reads its sessions and hears events`, { timeout: 20000 }, async (t) => {
    const { host, app, project } = await windowOn(t, minor);
    assert.equal(app.state.conn.status === "connected" && app.state.conn.hello.minor, minor);
    assert.deepEqual(
      app.state.sessions!.map((s) => s.name),
      ["First"],
    );
    // events.want from minor 4; an older host sends every event, and is not asked.
    const named = host.wanted[0];
    assert.equal(named !== undefined, minor >= 4, `events named: ${named && [...named]}`);
    assert.equal(
      host.calls.some((c) => c.method === "events.want"),
      minor >= 4,
    );
    const later = host.addSession(project.id, "Later");
    host.emit("session.changed", later);
    await until(() => app.state.sessions!.some((s) => s.name === "Later"));
    // Nothing a host of this minor does not have was asked of it.
    const refused = host.calls.filter((c) => c.method === "files.find" || (minor < 4 && c.method === "events.want"));
    assert.deepEqual(refused, []);
  });

  test(`minor ${minor}: the command box's files come from files.find or the whole list`, { timeout: 20000 }, async (t) => {
    const { host, app, project } = await windowOn(t, minor);
    assert.equal(hostHas(app, "findFiles"), minor >= 7);
    let names: FileNames = {};
    function Names() {
      names = useFileNames(app, project.id, "", "ctrl", 0);
      return null;
    }
    const view = await mount(h(App.Provider, { value: app }, h(Names, {})));
    t.after(() => view.unmount());
    await until(() => (names.value ?? []).length > 0);
    assert.ok(names.value!.includes("src/Controller.ts"), `names ${names.value}`);
    const asked = host.calls.map((c) => c.method).filter((m) => m === "files.find" || m === "files.names");
    assert.deepEqual([...new Set(asked)], [minor >= 7 ? "files.find" : "files.names"]);
  });

  test(`minor ${minor}: several answers at once are offered only where the host takes them`, async (t) => {
    const { app } = await windowOn(t, minor);
    const why = whyHostCannot(app, "answers");
    if (minor >= 6) assert.equal(why, undefined);
    else assert.match(why!, /^Update Flockdeck on .+ to answer several questions from here\.$/);
  });

  test(`minor ${minor}: a start refused for low memory is asked about and sent again with startAnyway`, { timeout: 20000 }, async (t) => {
    const { host, app, project } = await windowOn(t, minor);
    host.lowMemory = "2 GB free; a session takes about 1 GB.";
    const asked = await startOrAsk(app, async (startAnyway) => {
      await app.transport.call("sessions.start", { projectId: project.id, name: "Big", startAnyway, cols: 80, rows: 24 });
    });
    assert.equal(asked, true);
    const dialog = app.state.dialog;
    assert.ok(dialog?.kind === "confirm" && dialog.action === "Start anyway");
    await dialog.run();
    const starts = host.calls.filter((c) => c.method === "sessions.start").map((c) => (c.params as { startAnyway?: boolean }).startAnyway);
    assert.deepEqual(starts, [undefined, true]);
    assert.ok(host.sessions.some((s) => s.name === "Big"));
  });
}

// Minors 10 to 17, each against a host of the minor before it and one of it:
// the window offers and sends only what the host has, and says what an
// older host lacks. Each fails if its gate is taken out.

/** The desk's Changes, with ChangesTool and the dialogs, on a host of minor. */
async function changesOn(t: { after(f: () => unknown): void }, minor: number, prepare: (host: FakeHost, projectId: string) => void = () => {}) {
  const host = new FakeHost();
  host.minor = minor;
  const p = host.addProject("orchard", "/o", { "a.txt": "one\n" });
  prepare(host, p.id);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
  await app.refreshStatus();
  const view = await mount(h(App.Provider, { value: app }, [h(ChangesTool, {}), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await settled();
  return { host, app, view, projectId: p.id };
}

test("minor 10: a host before it sends no writes, and the commit box still names a session working in the checkout", { timeout: 20000 }, async (t) => {
  for (const minor of [9, 10]) {
    const { host, app, view, projectId } = await changesOn(t, minor, (host, id) => host.changes.set(id, [{ path: "a.txt", index: " ", worktree: "M", conflict: false }]));
    const s = host.addSession(projectId, "Fix login", { checkout: "", state: "working" });
    // A host of 10 says what it wrote; one before it has nothing to say.
    if (minor >= 10) host.setSession(s.id, { writes: [{ path: "a.txt", at: new Date(Date.now() - 5000).toISOString() }] });
    else host.setSession(s.id, { state: "working" });
    await settled(() => app.store.set({ commitMessage: "Fix" }));
    const said = () => view.root.querySelector(".commit .is-waiting")?.textContent ?? "";
    await until(() => said().startsWith("Fix login is working in this checkout"));
    assert.equal(said().includes("wrote a.txt"), minor >= 10, `${minor}: ${said()}`);
  }
});

test("minor 13: a stale lock is offered Unlock only by a host that says it is there", { timeout: 20000 }, async (t) => {
  const { staleLockText } = await import("../src/changes/StaleLock.tsx");
  for (const minor of [12, 13]) {
    const { host, view } = await changesOn(t, minor, (host) => (host.staleLock = true));
    await settled();
    if (minor >= 13) await until(() => view.root.textContent!.includes(staleLockText));
    assert.equal(view.root.textContent!.includes(staleLockText), minor >= 13);
    assert.equal(
      [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Unlock"),
      minor >= 13,
    );
    assert.ok(!host.calls.some((c) => c.method === "vcs.unlock"));
  }
});

test("minor 14: a host before it names no helper limits, and Team takes its 4 at once", async (t) => {
  const sessions = [{ id: "lead", projectId: "p", name: "lead", state: "idle" }, ...["a", "b", "c", "d"].map((id) => ({ id, projectId: "p", name: id, state: "working", parentId: "lead" }))] as Session[];
  const helpers = ["a", "b", "c", "d"].map((sessionId) => ({ sessionId, parentId: "lead", name: sessionId, state: "working", finished: false, readByParent: false }) as Helper);
  for (const minor of [13, 14]) {
    const host = new FakeHost();
    host.minor = minor;
    host.team = { helpers, pending: [], perSession: 6, onComputer: 8 };
    const app = deskController(createClient(host.connect), memoryStorage());
    t.after(() => (app.dispose(), app.transport.close()));
    await until(() => app.state.conn.status === "connected");
    let team: TeamState | undefined;
    followTeam(app.transport, (x) => (team = x));
    await until(() => team !== undefined);
    const line = nodeLine(tree(sessions, team!.helpers, "p", team)[0]!, "manager");
    // An older host's limit is 4, and these 4 are at it; this host's is 6.
    assert.equal(/4 of 4 helpers running, the most at once/.test(line), minor < 14, `${minor}: ${line}`);
  }
});

test("minor 15: a download is offered Cancel only by a host that can end one", { timeout: 20000 }, async (t) => {
  const { ProviderSettings } = await import("../src/providers/ProviderSettings.tsx");
  for (const minor of [14, 15]) {
    const host = new FakeHost();
    host.minor = minor;
    host.addProject("orchard", "/o");
    const again = deskController(createClient(host.connect), memoryStorage());
    t.after(() => (again.dispose(), again.transport.close()));
    await until(() => again.state.conn.status === "connected");
    host.providers = [{ id: "loc", name: "Local", kind: "ollama", model: "qwen3:30b", port: 11435 }];
    await again.readProviders();
    host.providerStates.set("loc", { id: "loc", state: "refused", code: "model_missing", reason: "the model is not downloaded: qwen3:30b" });
    const view = await mount(h(App.Provider, { value: again }, h(ProviderSettings, null)));
    t.after(() => view.unmount());
    await until(() => view.root.textContent!.includes("Not running"));
    await settled(() => button(view.root, "Download model").click());
    await until(() => view.root.textContent!.includes("Downloading") || [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Cancel download"));
    await settled();
    assert.equal([...view.root.querySelectorAll("button")].some((b) => b.textContent === "Cancel download"), minor >= 15, String(minor));
    assert.ok(!host.calls.some((c) => c.method === "providers.cancelPull"));
  }
});

test("minor 16: two commits are offered Compare only by a host that compares two commits", { timeout: 20000 }, async (t) => {
  const { GitLogTab } = await import("../src/gitlog/GitLog.tsx");
  const [a, b, c] = ["a".repeat(40), "b".repeat(40), "c".repeat(40)];
  for (const minor of [15, 16]) {
    const { host, app } = await changesOn(t, minor, (host) => {
      host.commits = [
        { id: a, parents: [b], author: "Ada", email: "ada@example.com", date: "2026-03-01T10:00:00Z", subject: "Third" },
        { id: b, parents: [c], author: "Ada", email: "ada@example.com", date: "2026-02-01T10:00:00Z", subject: "Second" },
        { id: c, parents: [], author: "Ada", email: "ada@example.com", date: "2026-01-01T10:00:00Z", subject: "First" },
      ];
    });
    const log = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
    t.after(() => log.unmount());
    await until(() => log.root.querySelectorAll(".change").length === 3);
    const row = (i: number) => log.root.querySelectorAll<HTMLButtonElement>(".change-path")[i]!;
    for (const i of [2, 0]) await settled(() => row(i).dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, ctrlKey: true })));
    assert.equal(/to compare, cherry-pick or revert them/.test(log.root.querySelector(".log-picked")!.textContent!), minor >= 16);
    await settled(() => log.root.querySelectorAll(".change")[0]!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
    const items = [...document.querySelectorAll('[role="menuitem"]')].map((x) => x.textContent);
    assert.equal(items.includes("Compare these two"), minor >= 16, `${minor}: ${items}`);
    await settled(() => document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
    assert.ok(!host.calls.some((x) => x.method === "vcs.worktreeDiff" && x.params.from));
  }
});

test("minor 17: a shelve names the files it left only on a host that leaves them", async (t) => {
  for (const minor of [16, 17]) {
    const host = new FakeHost();
    host.minor = minor;
    host.shelveLeft = ["a.txt"];
    const p = host.addProject("orchard", "/o", { "a.txt": "one\n" });
    host.changes.set(p.id, [{ path: "a.txt", index: " ", worktree: "M", conflict: false }]);
    const app = deskController(createClient(host.connect), memoryStorage());
    t.after(() => (app.dispose(), app.transport.close()));
    await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
    shelve(app, { projectId: p.id, checkout: "" }, { paths: ["a.txt"] });
    const dialog = app.state.dialog;
    assert.ok(dialog?.kind === "rename");
    await dialog.run("mine");
    const said = app.state.toast?.text ?? "";
    assert.equal(said.includes("a.txt changed while shelving"), minor >= 17, `${minor}: ${said}`);
  }
});
