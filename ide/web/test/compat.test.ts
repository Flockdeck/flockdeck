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
import { mount, settled, until } from "./dom.ts";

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
