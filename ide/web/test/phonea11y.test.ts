// What a screen reader meets on the phone: where the focus goes between
// screens, and the live regions that read out what arrives.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { PhoneShell } from "../src/phone/app/PhoneShell.tsx";
import { mount, settled, until, window } from "./dom.ts";

async function phone(t: { after(f: () => unknown): void }) {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Fixes", { state: "working", termId: "t1" });
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  return { host, app, view, s };
}

const active = (): Element | null => window.document.activeElement as unknown as Element | null;

test("on the phone a screen that opens takes the focus to its heading, and Back gives it to the row it came from", { timeout: 20000 }, async (t) => {
  const { view } = await phone(t);
  const side = () => view.root.querySelector<HTMLButtonElement>('[aria-label="Branch: what Fixes did"]');
  await until(() => !!side());
  side()!.focus();
  await settled(() => side()!.click());
  await until(() => view.root.querySelector("h1")?.textContent === "Fixes on its branch");
  await until(() => active() === view.root.querySelector("h1"));
  assert.equal(view.root.querySelector("h1")!.getAttribute("tabindex"), "-1");
  const back = view.root.querySelector<HTMLButtonElement>(".phone-back")!;
  back.focus();
  await settled(() => back.click());
  await until(() => active() === side());
});

test("on the phone a tab that is pressed keeps the focus, so the tab bar can be walked", { timeout: 20000 }, async (t) => {
  const { view } = await phone(t);
  const tab = (name: string) => [...view.root.querySelectorAll<HTMLButtonElement>(".phone-tabs button")].find((b) => b.textContent?.startsWith(name))!;
  await until(() => !!tab("Start"));
  tab("Start").focus();
  await settled(() => tab("Start").click());
  await until(() => view.root.querySelector('.phone-tabs [aria-current="page"]')?.textContent === "Start");
  await new Promise((r) => setTimeout(r, 50));
  assert.ok(active() === tab("Start"));
});

test("on the phone a card that arrives on the open session is read out", { timeout: 20000 }, async (t) => {
  const { host, view, s } = await phone(t);
  const row = () => view.root.querySelector<HTMLButtonElement>(`[data-focus-key="${s.id}"]`);
  await until(() => !!row());
  await settled(() => row()!.click());
  await until(() => !!view.root.querySelector(".phone-asking"));
  const region = view.root.querySelector(".phone-asking")!;
  assert.equal(region.getAttribute("role"), "status");
  assert.equal(region.textContent, "");
  const r = { id: "r1", sessionId: s.id, kind: "permission", toolName: "Bash", toolInput: { command: "make" }, openedAt: "2026-12-05T10:00:00Z", outcome: "open" } as const;
  host.requests.push({ ...r });
  host.emit("request.changed", { ...r });
  await until(() => /Claude is asking/.test(view.root.querySelector(".phone-asking")?.textContent ?? ""));
  // The same region, there before the card, now says so.
  assert.ok(view.root.querySelector(".phone-asking") === region);
  // Below the terminal, by the keys, where the thumb is.
  const screen = view.root.querySelector(".phone-term-screen")!;
  assert.ok(screen.compareDocumentPosition(region) & Node.DOCUMENT_POSITION_FOLLOWING, "the button comes after the terminal");
});

test("on the phone a drop that is over quickly shows only in the status line, with no band", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Fixes", { state: "working", termId: "t1" });
  const app = new Controller(createClient(host.connect, { backoff: [0.3] }), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  const status = () => view.root.querySelector(".phone-status")!.textContent;
  await until(() => app.state.conn.status === "connected" && !!view.root.querySelector(".phone-row"));
  host.disconnect();
  await until(() => status() === "offline");
  assert.ok(!view.root.querySelector(".phone-lost"), "no band yet");
  await until(() => app.state.conn.status === "connected");
  await until(() => status() !== "offline");
  assert.ok(!view.root.querySelector(".phone-lost"), "and none after");
  // A drop that was never said does not have its end said either.
  await settled();
  assert.ok(![...view.root.querySelectorAll(".sr[role=status]")].some((x) => x.textContent!.includes("again.")), "the return is not said");
});

test("on the phone a dropped connection keeps the screen under a band, and the return is said", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Fixes", { state: "working", termId: "t1" });
  // Tried again at once, and closed after, so no retry outlives the test.
  const app = new Controller(createClient(host.connect, { backoff: [0.05] }), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false, bandAfter: 50 })));
  t.after(() => view.unmount());
  const row = () => view.root.querySelector<HTMLButtonElement>(`[data-focus-key="${s.id}"]`);
  await until(() => !!row());
  host.down = true;
  host.disconnect();
  await until(() => !!view.root.querySelector(".phone-lost.is-over"));
  assert.ok(row(), "the sessions stay on screen");
  assert.match(view.root.querySelector(".phone-lost")!.textContent!, /Cannot reach/);
  assert.ok([...view.root.querySelectorAll("button")].some((b) => b.textContent === "Try again"));
  // Typing, the band keeps its title and its primary button (phone.css): those are these.
  assert.match(view.root.querySelector(".phone-lost h2")?.textContent ?? "", /Cannot reach/);
  assert.ok(view.root.querySelector(".phone-lost .btn-primary")?.textContent === "Try again");
  // The alert holds what is said, not Try again, whose busy label changes at each retry.
  const alert = view.root.querySelector(".phone-lost [role=alert]")!;
  assert.match(alert.textContent!, /Cannot reach/);
  assert.ok(![...view.root.querySelectorAll("[role=alert]")].some((a) => a.querySelector("button")), "no button in an alert");
  host.down = false;
  await until(() => !view.root.querySelector(".phone-lost"));
  await until(() => [...view.root.querySelectorAll(".sr[role=status]")].some((x) => x.textContent === `Connected to ${app.machine} again.`));
});

test("an answer cut off by a dropped link is said on its card, and once back, the card still open can be answered again", { timeout: 20000 }, async (t) => {
  const { RequestCard } = await import("../src/phone/cards/Cards.tsx");
  const { button, isOff } = await import("./dom.ts");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Prunes", { state: "waiting", waitingFor: "permission", tool: "Bash" });
  const r = { id: "r1", sessionId: s.id, kind: "permission", toolName: "Bash", toolInput: { command: "make" }, openedAt: "2026-12-05T10:00:00Z", outcome: "open" } as const;
  host.requests.push({ ...r });
  const app = new Controller(createClient(host.connect, { backoff: [50] }), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.conn.status === "connected" && app.state.requests.length === 1);
  const view = await mount(h(App.Provider, { value: app }, h(RequestCard, { moved: false, first: true, request: app.state.requests[0]!, session: app.state.sessions!.find((x) => x.id === s.id)!, position: undefined })));
  t.after(() => view.unmount());
  // The answer is on its way when the tunnel drops.
  host.holding.add("requests.answer");
  await settled(() => button(view.root, "Allow").click());
  host.down = true;
  host.disconnect();
  await until(() => app.state.conn.status === "disconnected");
  await until(() => /connection was lost/i.test(view.root.textContent!));
  host.holding.clear();
  host.down = false;
  // As on coming back to the page.
  app.transport.retryNow();
  await until(() => app.state.conn.status === "connected", 5000);
  await until(() => !/connection was lost/i.test(view.root.textContent!));
  assert.ok(!isOff(button(view.root, "Allow")), "it can be answered again");
});

test("on the phone a row in More is read by its words, with no state dot named before them", { timeout: 20000 }, async (t) => {
  const { view } = await phone(t);
  const tab = [...view.root.querySelectorAll<HTMLButtonElement>(".phone-tabs button")].find((b) => b.textContent?.startsWith("More"))!;
  await settled(() => tab.click());
  const rows = () => [...view.root.querySelectorAll<HTMLElement>(".more .phone-row")];
  await until(() => rows().some((r) => r.textContent!.includes("All settings")));
  for (const r of rows()) assert.ok(r.querySelector('[role="img"]') === null, `${r.textContent} names a dot`);
  assert.ok(rows().every((r) => !!r.querySelector('.dot[aria-hidden="true"]') || !r.querySelector(".dot")));
});

test("on the phone Claude asking with no card says so in the same region, as a card does", { timeout: 20000 }, async (t) => {
  const { host, view, s } = await phone(t);
  const row = () => view.root.querySelector<HTMLButtonElement>(`[data-focus-key="${s.id}"]`);
  await until(() => !!row());
  await settled(() => row()!.click());
  await until(() => !!view.root.querySelector(".phone-asking"));
  const region = view.root.querySelector(".phone-asking")!;
  await settled(() => host.setSession(s.id, { state: "waiting", waitingFor: "permission", tool: "Bash" }));
  await until(() => region.textContent === "Claude is asking to use Bash. Answer below.");
  assert.ok(view.root.querySelector(".phone-asking") === region);
  await settled(() => host.setSession(s.id, { state: "working", waitingFor: undefined }));
  await until(() => region.textContent === "");
});
