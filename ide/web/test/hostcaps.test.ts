// A phone or browser on a newer Flockdeck than the desktop it reaches: what
// the older host does not have is left out, or says why it cannot be used,
// and nothing it would refuse is sent.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Minor } from "../../proto/ts/proto.ts";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { hostHas, whyHostCannot } from "../src/app/hostcaps.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { EditorArea } from "../src/app/EditorArea.tsx";
import { DockArea, PaneLayer } from "../src/dock/Panes.tsx";
import { ExternalTab } from "../src/editor/ExternalTab.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { Cards } from "../src/phone/cards/Cards.tsx";
import { General } from "../src/settings/General.tsx";
import { deskController } from "./deskapp.ts";
import { button, mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

/** A host of the first minor version: v1.0.14 and before. */
function olderHost(): FakeHost {
  const host = new FakeHost();
  host.minor = 0;
  return host;
}

async function connected(t: { after(f: () => unknown): void }, host: FakeHost, desk = true) {
  const p = host.addProject("orchard", "/o", { "a.ts": "a\n" });
  const app = desk ? deskController(createClient(host.connect), memoryStorage()) : new Controller(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.conn.status === "connected");
  await settled(() => app.switchProject(p.id));
  return { app, project: p };
}

test("hello's minor version says what the host has, and nothing is held back before it answers", async (t) => {
  const host = olderHost();
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  assert.equal(hostHas(app, "renameShell"), true, "not known yet");
  await until(() => app.state.conn.status === "connected");
  for (const f of ["renameShell", "externalFiles", "typedAnswers", "memoryAsk"] as const) assert.equal(hostHas(app, f), false, f);
  assert.equal(whyHostCannot(app, "typedAnswers"), "Update Flockdeck on build-01 to answer in your own words.");
  assert.equal(whyHostCannot(app, "externalFiles"), "Update Flockdeck on build-01 to read files outside the project.");

  const { app: current } = await connected(t, new FakeHost());
  assert.ok(Minor >= 1);
  for (const f of ["renameShell", "externalFiles", "typedAnswers", "memoryAsk"] as const) assert.equal(hostHas(current, f), true, f);
  assert.equal(whyHostCannot(current, "typedAnswers"), undefined);
});

test("a shell's tab menu leaves out Rename shell when the host cannot rename", { timeout: 20000 }, async (t) => {
  const { app } = await connected(t, olderHost());
  await app.openShell();
  app.showPane("terminal");
  const view = await mount(h(App.Provider, { value: app }, [h(DockArea, { area: "left" }), h(EditorArea, {}), h(DockArea, { area: "right" }), h(DockArea, { area: "bottom" }), h(PaneLayer, {})]));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".dock [role=tab]").length === 1);
  await settled(() => view.root.querySelector(".dock .tab")!.dispatchEvent(new window.MouseEvent("contextmenu", { bubbles: true, cancelable: true }) as unknown as Event));
  const items = [...view.root.querySelectorAll<HTMLElement>("[role=menuitem]")].map((m) => m.textContent ?? "");
  assert.ok(items.some((i) => i.startsWith("Close shell")), "the menu opened");
  assert.ok(!items.some((i) => i.startsWith("Rename shell")));
});

test("a file outside the project says to update the host, and asks it for nothing", { timeout: 20000 }, async (t) => {
  const host = olderHost();
  const { app } = await connected(t, host);
  const view = await mount(h(App.Provider, { value: app }, h(ExternalTab, { tab: { kind: "external", path: "C:\\Go\\src\\fmt\\print.go", line: 3 } })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Cannot show print.go"));
  assert.match(view.root.textContent!, /Update Flockdeck on build-01 to read files outside the project\./);
  assert.ok(!host.calls.some((c) => c.method === "lsp.external"));
});

test("a question card's own answer is disabled, with the reason, when the host takes only its choices", { timeout: 20000 }, async (t) => {
  const host = olderHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Asks", { state: "waiting", waitingFor: "question", tool: "AskUserQuestion" });
  const questions = [{ question: "Which colour?", multiSelect: false, options: [{ label: "Red", description: "" }, { label: "Blue", description: "" }] }];
  host.requests.push({ id: "q1", sessionId: s.id, kind: "question", toolName: "AskUserQuestion", toolInput: { questions }, openedAt: "2026-12-05T10:00:00Z", outcome: "open" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.requests.length === 1 && app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(Cards, { session: s, onTerminal: () => {}, onBack: () => {} })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".req-own"));
  const send = button(view.root, "Send answer");
  assert.equal(send.getAttribute("title"), "Update Flockdeck on build-01 to answer in your own words.");
  const field = view.root.querySelector<HTMLTextAreaElement>(".req-own textarea")!;
  await settled(() => {
    field.value = "Teal";
    field.dispatchEvent(new window.InputEvent("input", { bubbles: true }) as unknown as Event);
  });
  await settled(() => view.root.querySelector(".req-own")!.dispatchEvent(new window.Event("submit", { bubbles: true, cancelable: true }) as unknown as Event));
  assert.ok(!host.calls.some((c) => c.method === "requests.answer"), "nothing the host would refuse is sent");
  // Its choices still answer.
  await settled(() => button(view.root, "Red").click());
  await until(() => host.calls.some((c) => c.method === "requests.answer"));
});

test("Settings leaves out asking when memory is low when the host never asks", { timeout: 20000 }, async (t) => {
  const label = "Ask before starting a session when memory is low";
  for (const [host, shown] of [[olderHost(), false], [new FakeHost(), true]] as const) {
    const { app } = await connected(t, host);
    const view = await mount(h(App.Provider, { value: app }, h(General, null)));
    t.after(() => view.unmount());
    await until(() => view.root.textContent!.includes("Local history"));
    assert.equal(view.root.textContent!.includes(label), shown);
  }
});
