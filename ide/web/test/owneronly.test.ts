// What a Watch device sees of what only an Owner can do: one phrase
// everywhere, actions left out, and controls that show state disabled with
// the phrase as their reason.
import { mount, until, window } from "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { errorText } from "../src/app/errors.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { ChangesTool } from "../src/changes/Changes.tsx";
import { ownerOnly } from "../src/devices/model.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { HostError } from "../src/net/transport.ts";
import { ProjectsTab } from "../src/projects/ProjectsTab.tsx";

after(() => window.happyDOM.close());

function sources(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? sources(join(dir, e.name)) : /\.tsx?$/.test(e.name) ? [join(dir, e.name)] : []));
}

test("a Watch device is told one phrase, from a disabled control, a screen and a refusal alike", () => {
  assert.equal(ownerOnly, "Only an Owner device can do this");
  assert.equal(errorText(new HostError("forbidden", "role watch may not call vcs.commit"), "desk"), ownerOnly);
  // The phrases it replaced, written out again in the window's text.
  const old = /"[^"\n]*(can only watch|Only an Owner device can (?!do this))[^"\n]*"|>[^<{\n]*(can only watch|Only an Owner device can (?!do this))/;
  const found = sources("src")
    .filter((f) => !f.replaceAll("\\", "/").endsWith("net/fake.ts"))
    .filter((f) => old.test(readFileSync(f, "utf8")));
  assert.deepEqual(found, []);
});

async function screen(t: { after(f: () => unknown): void }, role: "owner" | "watch", view: () => preact.ComponentChildren) {
  const host = new FakeHost();
  host.role = role;
  const p = host.addProject("orchard", "/o", { "a.txt": "one\n" });
  host.changes.set(p.id, [{ path: "a.txt", index: ".", worktree: "M", conflict: false }]);
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => typeof app.state.status === "object" && !!app.state.projects);
  const shown = await mount(h(App.Provider, { value: app }, view()));
  t.after(() => shown.unmount());
  await until(() => shown.root.textContent!.length > 0);
  const labels = () => [...shown.root.querySelectorAll("button")].map((b) => b.textContent!.trim());
  return { root: shown.root, labels };
}

test("Changes leaves out a Watch device's actions and disables the file boxes with the phrase", { timeout: 20000 }, async (t) => {
  const owner = await screen(t, "owner", () => h(ChangesTool, {}));
  await until(() => owner.labels().includes("Fetch"));
  for (const label of ["Fetch", "Pull", "Push...", "Revert", "Commit 1"]) assert.ok(owner.labels().includes(label), `an owner has ${label}`);

  const watch = await screen(t, "watch", () => h(ChangesTool, {}));
  await until(() => !!watch.root.querySelector(".change"));
  for (const label of ["Fetch", "Pull", "Push...", "Revert", "Commit 1"]) assert.ok(!watch.labels().includes(label), `a Watch device is offered ${label}`);
  const box = watch.root.querySelector<HTMLInputElement>(".change input[type=checkbox]")!;
  assert.equal(box.disabled, true);
  assert.equal(box.closest("label")!.title, ownerOnly);
});

test("the Projects tab offers a Watch device no Open, Rename or Close", { timeout: 20000 }, async (t) => {
  const watch = await screen(t, "watch", () => h(ProjectsTab, {}));
  await until(() => /orchard/.test(watch.root.textContent!));
  for (const label of ["Open", "Rename", "Close"]) assert.ok(!watch.labels().includes(label), `a Watch device is offered ${label}`);
  assert.equal(watch.root.querySelector("input"), null);
});
