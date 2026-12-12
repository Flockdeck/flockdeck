// The sessions list's offer to notify this phone when a session needs an answer.
// Imported first: it gives the components below a DOM.
import { button, mount, settled, until, window } from "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { memoryStorage } from "../src/app/storage.ts";
import { deskController } from "./deskapp.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { blockedText, defaultKinds } from "../src/notify/push.ts";
import { App } from "../src/app/ctx.ts";
import { RemoteContext } from "../src/devices/Remote.tsx";
import { Roster } from "../src/phone/sessions/Roster.tsx";
import { laterText, onText, PushOffer } from "../src/phone/sessions/PushOffer.tsx";
import { offerPutOff } from "../src/phone/sessions/offer.ts";
import { fakeBrowser, vapid } from "./fakepush.ts";

after(() => window.happyDOM.close());

/** The offer to push to this phone, on a host with push and this device not yet pushed to. */
async function offer(t: { after(f: () => unknown): void }, props: Partial<Parameters<typeof PushOffer>[0]> = {}, ask: "granted" | "denied" = "granted") {
  const host = new FakeHost();
  host.push = { key: vapid, self: "d1", devices: [] };
  const app = deskController(createClient(host.connect), memoryStorage());
  app.notifier = { permission: () => ask, ask: async () => ask, show: () => true };
  t.after(() => (app.dispose(), app.transport.close()));
  await until(() => app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(PushOffer, { machine: "m1", browser: fakeBrowser().browser, place: android, ...props })));
  t.after(() => view.unmount());
  const shown = () => !!view.root.querySelector(".phone-offer");
  return { host, app, root: view.root, shown };
}
const android = { platform: "Linux armv8l", touchPoints: 5, standalone: false };
const iphone = { platform: "iPhone", touchPoints: 5, standalone: false };

test("a phone not yet pushed to is offered notifications; Turn on subscribes it with the usual kinds, and the offer goes", { timeout: 20000 }, async (t) => {
  const { host, app, root, shown } = await offer(t);
  await until(shown);
  await settled(() => button(root, "Turn on notifications").click());
  await until(() => !shown());
  assert.deepEqual(host.calls.filter((c) => c.method === "push.subscribe").map((c) => (c.params as { kinds: unknown }).kinds), [defaultKinds]);
  assert.equal(app.state.toast?.text, onText);
});

test("Not now puts the offer off for that machine on this phone, and says where to turn it on", { timeout: 20000 }, async (t) => {
  const { app, root, shown } = await offer(t);
  await until(shown);
  await settled(() => button(root, "Not now").click());
  assert.ok(!shown());
  assert.ok(offerPutOff(app.storage, "m1") && !offerPutOff(app.storage, "m2"));
  assert.equal(app.state.toast?.text, laterText);
});

test("a browser that blocks notifications says so, and the offer stays", { timeout: 20000 }, async (t) => {
  const { host, root, shown } = await offer(t, {}, "denied");
  await until(shown);
  await settled(() => button(root, "Turn on notifications").click());
  await until(() => root.textContent!.includes(blockedText));
  assert.ok(shown());
  assert.ok(!host.calls.some((c) => c.method === "push.subscribe"));
});

test("Safari on an iPhone is told to use the Home Screen first; a browser without push, or a phone already pushed to, is offered nothing", { timeout: 20000 }, async (t) => {
  const safari = await offer(t, { browser: undefined, place: iphone });
  await until(safari.shown);
  assert.match(safari.root.textContent!, /Add to Home Screen/);
  assert.ok(![...safari.root.querySelectorAll("button")].some((b) => b.textContent === "Turn on notifications"));
  const other = await offer(t, { browser: undefined, place: android });
  await until(() => other.host.calls.some((c) => c.method === "push.status"));
  await settled();
  assert.ok(!other.shown());
  const host = new FakeHost();
  host.push = { key: vapid, self: "d1", devices: [{ id: "d1", name: "phone", kinds: defaultKinds }] };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  const view = await mount(h(App.Provider, { value: app }, h(PushOffer, { machine: "m1", browser: fakeBrowser().browser, place: android })));
  t.after(() => view.unmount());
  await until(() => host.calls.some((c) => c.method === "push.status"));
  await settled();
  assert.ok(!view.root.querySelector(".phone-offer"), "already pushed to");
});

test("the sessions list of a remote window loads the offer, unless it was put off for the machine", { timeout: 20000 }, async (t) => {
  const roster = async (putOff: boolean) => {
    const host = new FakeHost();
    host.push = { key: vapid, self: "d1", devices: [] };
    const storage = memoryStorage();
    if (putOff) storage.setItem("flockdeck.pushOffer", JSON.stringify(["m1"]));
    const app = deskController(createClient(host.connect), storage);
    t.after(() => (app.dispose(), app.transport.close()));
    await until(() => !!app.state.sessions);
    const remote = { machineId: "m1", leave: () => {}, forget: () => {}, trouble: "unreachable" as const };
    const props = { onOpen: () => {}, onBranch: () => {}, onStart: () => {}, onTeam: () => {} };
    const view = await mount(h(App.Provider, { value: app }, h(RemoteContext.Provider, { value: remote }, h(Roster, props))));
    t.after(() => view.unmount());
    return host;
  };
  const offered = await roster(false);
  await until(() => offered.calls.some((c) => c.method === "push.status"));
  const putOff = await roster(true);
  await new Promise((r) => setTimeout(r, 100));
  assert.ok(!putOff.calls.some((c) => c.method === "push.status"), "the offer's code is not even loaded");
});
