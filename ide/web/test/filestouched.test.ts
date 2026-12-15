// The host leaves a session's files touched out of session.changed while
// they are as they were, so the window keeps the list it has.
import { test } from "node:test";
import assert from "node:assert/strict";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { until } from "./dom.ts";

test("a change without the files touched keeps the ones the window has", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", {});
  const s = host.addSession(p.id, "one", { filesTouched: ["a.go"] });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const shown = () => app.state.sessions?.find((x) => x.id === s.id);
  await until(() => shown() !== undefined);
  const { filesTouched: _, ...brief } = s;
  host.emit("session.changed", { ...brief, name: "renamed" });
  await until(() => shown()?.name === "renamed");
  assert.deepEqual(shown()?.filesTouched, ["a.go"]);
  host.emit("session.changed", { ...s, filesTouched: ["a.go", "b.go"] });
  await until(() => shown()?.filesTouched?.length === 2);
});
