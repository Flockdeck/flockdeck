// Text that agents, repositories and other people write is drawn as text:
// a name holding a bidi override shows the override instead of obeying it,
// wherever it is named, in the file tree and in what asks before acting on
// it; and a link opens only a web address, saying where it goes.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { Dialogs, Toast } from "../src/app/Overlays.tsx";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { FileTree } from "../src/files/Tree.tsx";
import { mount, settled, until } from "./dom.ts";
import { inline } from "../src/whatsnew/markdown.ts";
import { opensAt, watchLinks } from "../src/term/links.ts";
import type { Terminal } from "@xterm/xterm";

// invoice<U+202E>fdp.exe reads as invoiceexe.pdf where the override is obeyed.
const disguised = "invoice‮fdp.exe";

test("a file whose name holds a bidi override shows it in the tree, and in the question before deleting it", async (t) => {
  const host = new FakeHost();
  const project = host.addProject("orchard", "/work/orchard", { [disguised]: "x" });
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: project.id, checkout: "" });
  const view = await mount(h(App.Provider, { value: app }, [h(FileTree, {}), h(Dialogs, {}), h(Toast, null)]));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await until(() => (view.root.textContent ?? "").includes("invoice"));
  const shown = () => view.root.textContent ?? "";
  assert.ok(!shown().includes("‮") && shown().includes("invoice\\u{202e}fdp.exe"), shown());

  await settled(() =>
    app.store.set({ dialog: { kind: "confirm", title: `Delete ${disguised}?`, text: `${disguised} is deleted.`, code: disguised, facts: [["File", disguised]], note: disguised, action: "Delete", busy: "Deleting...", run: async () => {} } }),
  );
  await until(() => !!view.root.querySelector(".confirm-text"));
  assert.ok(!shown().includes("‮"), `the question obeys the override: ${shown()}`);

  await settled(() => app.store.set({ dialog: undefined }));
  await settled(() => app.say(`Deleted ${disguised}.`));
  await until(() => !!view.root.querySelector(".toast"));
  assert.ok(!shown().includes("‮"), `the notice obeys the override: ${shown()}`);
});

test("release notes link only to https addresses; javascript:, data: and file: stay text", () => {
  for (const href of ["javascript:alert(1)", "data:text/html,<script>alert(1)</script>", "file:///etc/passwd", "http://example.com", "/settings"]) {
    const spans = inline(`[click](${href})`);
    assert.ok(spans.every((s) => s.kind !== "link"), `${href} became a link`);
  }
  assert.deepEqual(inline("[docs](https://flockdeck.ai/docs)"), [{ kind: "link", text: "docs", href: "https://flockdeck.ai/docs" }]);
});

test("a link a terminal program marks opens only a web address, and its hint says where it goes", () => {
  const opened: string[] = [];
  const term = { registerLinkProvider: () => ({ dispose() {} }) } as unknown as Terminal;
  const { handler } = watchLinks(term, { mac: false, touch: false }, (u) => opened.push(u));
  const click = { ctrlKey: true, metaKey: false } as MouseEvent;
  for (const uri of ["javascript:alert(1)", "data:text/html,x", "file:///etc/passwd", "vbscript:x"]) {
    assert.ok(!opensAt(uri));
    handler.activate(click, uri, {} as never);
  }
  assert.deepEqual(opened, []);
  handler.activate(click, "https://example.com/real", {} as never);
  assert.deepEqual(opened, ["https://example.com/real"]);
  // The text a program shows for the link may read as another address.
  const target = { title: "" } as HTMLElement;
  handler.hover!({ target } as unknown as MouseEvent, "https://evil.example/‮gro.kcedkcolf", {} as never);
  assert.ok(target.title.includes("https://evil.example/\\u{202e}gro.kcedkcolf"), target.title);
  handler.hover!({ target } as unknown as MouseEvent, "javascript:alert(1)", {} as never);
  assert.match(target.title, /does not open/);
});
