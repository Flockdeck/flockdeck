// The command box's search in files, with its toggles, in a browser DOM.
import "./dom.ts";
import { after, test } from "node:test";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { CommandBox } from "../src/search/CommandBox.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { mount, settled, window } from "./dom.ts";

after(() => window.happyDOM.close());

async function until(ok: () => boolean, ms = 10000): Promise<void> {
  const end = Date.now() + ms;
  while (!ok()) {
    if (Date.now() > end) throw new Error("timed out waiting");
    await settled();
  }
}

test("search in files by whole word and by pattern", { timeout: 30000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "run\nrunner\nf(x\n" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await settled(() => app.switchProject(p.id));
  app.store.set({ command: { chip: "Text in files" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  const root = view.root;
  const rows = () => [...root.querySelectorAll(".command-row")].map((r) => r.textContent ?? "");
  const type = (text: string) =>
    settled(() => {
      const input = root.querySelector<HTMLInputElement>("input[role=combobox]")!;
      input.value = text;
      input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
    });
  const toggle = (label: string) =>
    settled(() => {
      const box = [...root.querySelectorAll("label.check")].find((l) => l.textContent === label)!.querySelector("input")!;
      box.click();
    });

  await type("run");
  await until(() => rows().length === 2);
  await toggle("Whole word");
  await until(() => rows().length === 1 && rows()[0]!.includes("a.ts:1"));

  await toggle("Whole word");
  await type("f(");
  await until(() => rows().length === 1 && rows()[0]!.includes("a.ts:3"));
  await toggle("Regex");
  await until(() => root.textContent!.includes("Search failed: the pattern is not valid"));
  await type("^r\\w+r$");
  await until(() => rows().length === 1 && rows()[0]!.includes("a.ts:2"));
});
