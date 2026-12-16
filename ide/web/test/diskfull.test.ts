// The disk holding the host's state refuses writes: every window says which
// disk and what was not saved, until the host says it takes writes again.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { DiskFull } from "../src/app/DiskFull.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { deskController } from "./deskapp.ts";
import { mount, settled, until } from "./dom.ts";

const said = "The disk holding /state is full, so Flockdeck could not save the session list. Free some space: Flockdeck saves again once there is room.";

test("a full disk is said until the host takes writes again", async (t) => {
  const host = new FakeHost();
  const app = deskController(createClient(host.connect), memoryStorage());
  const view = await mount(h(App.Provider, { value: app }, h(DiskFull, {})));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await until(() => app.state.conn.status === "connected");
  assert.ok(!view.root.querySelector(".banner"), "nothing is said while the disk takes writes");

  await settled(() => host.emit("host.notice", { kind: "diskFull", message: said }));
  await until(() => !!view.root.querySelector(".banner"));
  assert.ok((view.root.textContent ?? "").includes(said), view.root.textContent ?? "");

  await settled(() => host.emit("host.notice", { kind: "diskFull", message: "" }));
  await until(() => !view.root.querySelector(".banner"));
});
