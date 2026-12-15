// Scratch files: made, listed, renamed and deleted from the Scratches list,
// kept by the host apart from the project's files, and left out of git.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { FileTree } from "../src/files/Tree.tsx";
import { fileHistoryItems } from "../src/gitlog/model.ts";
import { gitFile } from "../src/repos/repos.ts";
import { crumbPath } from "../src/sessions/model.ts";
import { ScratchCheckout } from "../src/scratch/model.ts";
import { scratchLanguages, scratchName } from "../src/scratch/languages.ts";
import { button, mount, settled, until, window } from "./dom.ts";

const lang = (id: string) => scratchLanguages.find((l) => l.id === id)!;

test("a new scratch file is named for its language, numbered past the names taken", () => {
  assert.equal(scratchName("", lang("go"), []), "scratch.go");
  assert.equal(scratchName("", lang("go"), ["scratch.go", "Scratch 2.go"]), "scratch 3.go");
  assert.equal(scratchName("notes.md", lang("markdown"), []), "notes.md", "the extension typed is not doubled");
  assert.equal(scratchName(" query ", lang("text"), ["query.txt"]), "query 2.txt");
});

test("a scratch file has no git or local history, and its breadcrumb says Scratches", () => {
  assert.deepEqual(fileHistoryItems(() => {}, ScratchCheckout, "a.go"), []);
  assert.equal(fileHistoryItems(() => {}, "", "a.go").length, 3);
  assert.equal(gitFile(undefined, "/o", ScratchCheckout, "a.go"), undefined);
  assert.equal(crumbPath({ name: "orchard", root: "/o" }, ScratchCheckout, "a.go"), "orchard / Scratches / a.go");
});

const input = (el: HTMLInputElement | HTMLSelectElement, value: string) => {
  el.value = value;
  el.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
};
const scratchRows = (root: HTMLElement) => [...root.querySelectorAll<HTMLElement>("[data-scratch]")].map((r) => r.dataset.scratch);

test("Scratches makes, opens, renames and deletes scratch files, apart from the project's own", { timeout: 30000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "a\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, [h(FileTree, {}), h(Dialogs, {})]));
  t.after(() => view.unmount());
  const body = document.body as unknown as HTMLElement;

  // The list starts closed; open and empty, it offers a new one.
  const header = () => [...view.root.querySelectorAll<HTMLElement>(".tree-row")].find((r) => r.textContent?.includes("Scratches"));
  await until(() => !!header());
  await settled(() => header()!.click());
  await settled(() => button(view.root, "New scratch file...").click());
  await until(() => !!body.querySelector("select"));
  await settled(() => input(body.querySelector<HTMLSelectElement>("select")!, "go"));
  await settled(() => button(body, "Create").click());
  await until(() => !!host.scratch.get(p.id)?.has("scratch.go"));
  const shown = app.activeTab();
  assert.deepEqual(shown && { ...shown }, { kind: "file", path: "scratch.go", checkout: ScratchCheckout });
  await until(() => scratchRows(view.root).includes("scratch.go"));
  assert.ok(!host.files.get(p.id)!.has("scratch.go"), "the project's own files are not touched");

  // A second of the same language takes the next number.
  await settled(() => app.newScratch());
  await settled(() => input(body.querySelector<HTMLSelectElement>("select")!, "go"));
  await settled(() => button(body, "Create").click());
  await until(() => scratchRows(view.root).join() === "scratch 2.go,scratch.go");

  // F2 renames, and the open tab follows.
  const row = (name: string) => view.root.querySelector<HTMLElement>(`[data-scratch="${name}"] [role=treeitem]`)!;
  await settled(() => row("scratch.go").dispatchEvent(new window.KeyboardEvent("keydown", { key: "F2", bubbles: true }) as unknown as Event));
  const field = () => body.querySelector<HTMLInputElement>(".dialog input, [role=dialog] input");
  await until(() => !!field());
  await settled(() => input(field()!, "notes.go"));
  await settled(() => button(body, "Rename").click());
  await until(() => host.scratch.get(p.id)!.has("notes.go") && !host.scratch.get(p.id)!.has("scratch.go"));
  await until(() => app.state.layout.groups[0]!.tabs.some((x) => x.kind === "file" && x.path === "notes.go" && x.checkout === ScratchCheckout));

  // Delete asks first, then the file and its tab go.
  await until(() => !!row("notes.go"));
  await settled(() => row("notes.go").dispatchEvent(new window.KeyboardEvent("keydown", { key: "Delete", bubbles: true }) as unknown as Event));
  await settled(() => button(body, "Delete").click());
  await until(() => !host.scratch.get(p.id)!.has("notes.go"));
  await until(() => !app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "file" && x.path === "notes.go")));
  await until(() => scratchRows(view.root).join() === "scratch 2.go");
});

test("a device that may only watch has no Scratches", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "a\n" });
  host.role = "watch";
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(FileTree, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".tree-row").length > 0);
  assert.ok(![...view.root.querySelectorAll(".tree-row")].some((r) => r.textContent?.includes("Scratches")));
});

test("Scratches that could not be read say to close and open them, which reads them again", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "a\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  await settled(() => app.switchProject(p.id));
  let down = true;
  const call = app.transport.call.bind(app.transport);
  app.transport.call = ((m: string, params: { checkout?: string }) =>
    m === "files.tree" && params.checkout === ScratchCheckout && down ? Promise.reject(new Error("gone")) : call(m as never, params as never)) as typeof app.transport.call;
  const view = await mount(h(App.Provider, { value: app }, h(FileTree, {})));
  t.after(() => view.unmount());
  const header = () => [...view.root.querySelectorAll<HTMLElement>(".tree-row")].find((r) => r.textContent?.includes("Scratches"));
  await until(() => !!header());
  await settled(() => header()!.click());
  await until(() => view.root.textContent!.includes("The scratch files could not be read. Close Scratches and open it to try again."));
  down = false;
  await settled(() => header()!.click());
  await settled(() => header()!.click());
  await until(() => view.root.textContent!.includes("New scratch file..."));
});
