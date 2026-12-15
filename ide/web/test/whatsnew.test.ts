// What's new: the release's notes, offered once on each device after an
// update and never on a first install, drawn with nothing in them run.
import { mount, settled, until, window, button } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Shell } from "../src/app/Shell.tsx";
import { Help } from "../src/settings/Help.tsx";
import { PhoneShell } from "../src/phone/app/PhoneShell.tsx";
import { parse } from "../src/whatsnew/markdown.ts";
import { offer, storedSeen } from "../src/whatsnew/model.ts";
import { Notes } from "../src/whatsnew/WhatsNew.tsx";

const notes = "# Flockdeck v1.0.14\n\nThe desktop app lives in the tray.\n\n## Sessions\n\n- Pin a session with `Alt+P`, on\n  every device.\n- **Queue prompt** takes the next one.\n";

test("each release is offered once on a device, and a first install offers none", () => {
  const storage = memoryStorage();
  const seen = storedSeen(storage);
  assert.equal(offer(seen, "1.0.14", false), false, "a first install");
  assert.equal(offer(seen, "1.0.14", false), false, "the same release again");
  assert.equal(offer(seen, "1.0.15", false), true, "an update");
  assert.equal(offer(seen, "1.0.15", false), false, "once");
  assert.equal(offer(storedSeen(memoryStorage()), "1.0.14", true), true, "a device that used Flockdeck before it kept what it was offered");
  assert.equal(offer(storedSeen(memoryStorage()), "dev", true), false, "a development build");
});

test("notes read as headings, paragraphs and lists, with code, strong text and https links", () => {
  assert.deepEqual(parse(notes), [
    { kind: "heading", level: 1, text: [{ kind: "text", text: "Flockdeck v1.0.14" }] },
    { kind: "paragraph", text: [{ kind: "text", text: "The desktop app lives in the tray." }] },
    { kind: "heading", level: 2, text: [{ kind: "text", text: "Sessions" }] },
    {
      kind: "list",
      items: [
        [{ kind: "text", text: "Pin a session with " }, { kind: "code", text: "Alt+P" }, { kind: "text", text: ", on every device." }],
        [{ kind: "strong", text: "Queue prompt" }, { kind: "text", text: " takes the next one." }],
      ],
    },
  ]);
  assert.deepEqual(parse("See [the docs](https://docs.flockdeck.ai/ide)."), [
    { kind: "paragraph", text: [{ kind: "text", text: "See " }, { kind: "link", text: "the docs", href: "https://docs.flockdeck.ai/ide" }, { kind: "text", text: "." }] },
  ]);
});

test("nothing in the notes becomes markup: HTML stays text and only an https link is one", async (t) => {
  const hostile = [
    '<script>window.ran = true</script> <img src=x onerror="window.ran = true">',
    "- [click](javascript:window.ran=true) and [file](file:///etc/passwd) and [data](data:text/html,x) and [here](/ws)",
  ].join("\n\n");
  const view = await mount(h(Notes, { blocks: parse(hostile) }));
  t.after(() => view.unmount());
  assert.ok(view.root.querySelector("script, img, [onerror]") === null);
  assert.match(view.root.textContent!, /<script>window.ran = true<\/script>/);
  assert.equal(view.root.querySelectorAll("a").length, 0);
  assert.match(view.root.textContent!, /click and file and data and here/);
  assert.equal((window as unknown as { ran?: boolean }).ran, undefined);
});

function updatedHost() {
  const host = new FakeHost();
  host.addProject("orchard", "/o");
  host.version = "1.0.14";
  host.releaseNotes = notes;
  return host;
}

test("after an update the first window offers the notes, Read opens them in a tab, and the next window offers nothing", { timeout: 20000 }, async (t) => {
  const host = updatedHost();
  const storage = memoryStorage();
  storage.setItem("flockdeck.whatsNew", "1.0.13");
  const app = deskController(createClient(host.connect), storage);
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".whatsnew-notice"));
  assert.match(view.root.querySelector(".whatsnew-notice")!.textContent!, /Flockdeck is updated to 1\.0\.14/);
  assert.ok(view.root.querySelector("dialog[open]") === null, "a notice, not a dialog");
  await settled(() => button(view.root.querySelector(".whatsnew-notice")!, "Read").click());
  await until(() => !!view.root.querySelector(".whatsnew"));
  assert.ok(view.root.querySelector(".whatsnew-notice") === null);
  assert.match(view.root.querySelector(".whatsnew h1")!.textContent!, /What's new in Flockdeck 1\.0\.14/);
  assert.match(view.root.querySelector(".whatsnew")!.textContent!, /Queue prompt takes the next one/);

  const again = deskController(createClient(host.connect), storage);
  t.after(() => again.dispose());
  await until(() => again.state.conn.status === "connected");
  await settled();
  assert.equal(again.state.whatsNew, undefined, "offered once on this device");
});

test("a first install offers nothing and asks the host nothing, and Help's What's new still opens the notes", { timeout: 20000 }, async (t) => {
  const host = updatedHost();
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  await settled();
  assert.equal(app.state.whatsNew, undefined);
  assert.ok(!host.calls.some((c) => c.method === "app.whatsNew"));
  const help = await mount(h(App.Provider, { value: app }, h(Help, {})));
  t.after(() => help.unmount());
  await settled(() => [...help.root.querySelectorAll(".setting-row")].find((r) => r.textContent!.startsWith("What's new"))!.querySelector("button")!.click());
  await until(() => !!app.state.whatsNew?.notes);
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((tab) => tab.kind === "whatsNew")));
  assert.equal(app.state.whatsNew!.offered, false);
});

test("Dismiss puts the notice away, and an update on a device that used Flockdeck before is offered too", { timeout: 20000 }, async (t) => {
  const host = updatedHost();
  const storage = memoryStorage();
  storage.setItem("flockdeck.project", "p1");
  const app = deskController(createClient(host.connect), storage);
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(Shell, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".whatsnew-notice"));
  await settled(() => button(view.root.querySelector(".whatsnew-notice")!, "Dismiss").click());
  assert.ok(view.root.querySelector(".whatsnew-notice") === null);
  assert.equal(storage.getItem("flockdeck.whatsNew"), "1.0.14");
});

test("on the phone the notice's Read opens the notes, and More has What's new", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const host = updatedHost();
  const storage = memoryStorage();
  storage.setItem("flockdeck.whatsNew", "1.0.13");
  const app = deskController(createClient(host.connect), storage);
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".whatsnew-notice"));
  await settled(() => button(view.root.querySelector(".whatsnew-notice")!, "Read").click());
  await until(() => !!view.root.querySelector(".whatsnew"));
  await settled(() => button(view.root, "Back to More").click());
  await until(() => [...view.root.querySelectorAll(".phone-row")].some((r) => r.textContent!.startsWith("What's new")));
  await settled(() => [...view.root.querySelectorAll<HTMLButtonElement>(".phone-row")].find((r) => r.textContent!.startsWith("What's new"))!.click());
  await until(() => !!view.root.querySelector(".whatsnew"));
});

test("a window open while its host was updated is offered a reload when it connects again, once, and a remote client is not", async (t) => {
  for (const remote of [false, true]) {
    const host = new FakeHost();
    host.version = "1.0.36";
    const client = createClient(host.connect);
    const app = deskController(client, memoryStorage(), 1440, remote ? "desk" : undefined);
    t.after(() => (app.dispose(), client.close()));
    const toast = () => app.state.toast;
    await until(() => app.state.conn.status === "connected");
    assert.equal(toast(), undefined, "the first connection");

    host.version = "1.0.37";
    host.disconnect();
    await until(() => app.state.conn.status !== "connected");
    client.retryNow();
    await until(() => app.state.conn.status === "connected");
    await settled();
    const said = toast()?.text ?? "";
    if (remote) {
      assert.ok(!said.includes("Reload this window"), said);
      continue;
    }
    assert.ok(said.includes("Flockdeck was updated to") && toast()?.action?.label === "Reload", said);

    app.store.set({ toast: undefined });
    host.disconnect();
    await until(() => app.state.conn.status !== "connected");
    client.retryNow();
    await until(() => app.state.conn.status === "connected");
    await settled();
    assert.ok(!(toast()?.text ?? "").includes("Reload this window"), "offered again for the same version");
  }
});
