import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { memoryStorage } from "../src/app/storage.ts";
import { Controller } from "../src/app/controller.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { watchPush } from "../src/notify/usePush.ts";
import { reportShowing } from "../src/notify/showing.ts";
import { settle } from "./fakedesk.ts";

const until = async (ok: () => boolean) => {
  for (let i = 0; i < 200 && !ok(); i++) await settle(10);
  assert.ok(ok(), "timed out waiting");
};
import { clearNotices, forgetPush, noPushText, pushScope, subscribe, syncPush, unsubscribe, type PushBrowser } from "../src/notify/push.ts";
import { toBase64url } from "../src/net/remote/text.ts";
import { answerAsks, askMessage, pushTapIn, takePushTap, tapIsFor, tapMessage, tapOf, tapTarget } from "../src/phone/app/pushTap.ts";
import type { Session } from "../../proto/ts/proto.ts";

const source = readFileSync(new URL("../../../public/sw.js", import.meta.url), "utf8");

test("the service worker only shows notifications, with fixed text", async () => {
  assert.doesNotMatch(source.replace(/\/\/.*$/gm, ""), /fetch|caches|importScripts|indexedDB|\.data\b|import\s*\(/);
  const handlers = new Map<string, (e: unknown) => void>();
  const shown: unknown[][] = [];
  runInNewContext(source, {
    self: {
      addEventListener: (name: string, h: (e: unknown) => void) => handlers.set(name, h),
      skipWaiting: () => {},
      registration: { scope: "https://app.example/push/m1/", showNotification: async (...args: unknown[]) => void shown.push(args) },
    },
    URL,
  });
  assert.deepEqual([...handlers.keys()].sort(), ["install", "notificationclick", "push", "pushsubscriptionchange"]);
  // Whatever a push claims to carry is never read.
  const hostile = { text: () => "secret project", json: () => ({ title: "secret" }) };
  handlers.get("push")!({ data: hostile, waitUntil: () => {} });
  assert.equal(JSON.stringify(shown), JSON.stringify([["Flockdeck", { body: "Something needs you", tag: "flockdeck-waiting", icon: "/icon-waiting-192.png" }]]));
});

/** A browser whose registrations are kept by scope, each with its own subscription. */
function fakeBrowser() {
  type Sub = { endpoint: string; options: { applicationServerKey: ArrayBuffer }; unsubscribe(): Promise<boolean> };
  const registrations = new Map<string, { scope: string; sub: Sub | null; closed: string[]; notices: string[]; pushManager: unknown; unregister(): Promise<boolean>; getNotifications(): Promise<{ close(): void }[]> }>();
  let n = 0;
  const browser = {
    serviceWorker: {
      register: async (_: string, o: { scope: string }) => {
        let r = registrations.get(o.scope);
        if (!r) {
          const reg = {
            scope: "https://app.example" + o.scope,
            sub: null as Sub | null,
            closed: [] as string[],
            notices: ["waiting"],
            pushManager: {
              getSubscription: async () => reg.sub,
              subscribe: async (opt: { applicationServerKey: Uint8Array }) =>
                (reg.sub = { endpoint: `https://push.example/${++n}`, options: { applicationServerKey: new Uint8Array(opt.applicationServerKey).buffer as ArrayBuffer }, unsubscribe: async () => ((reg.sub = null), true) }),
            },
            unregister: async () => registrations.delete(o.scope),
            getNotifications: async () => reg.notices.map((x) => ({ close: () => reg.closed.push(x) })),
          };
          registrations.set(o.scope, (r = reg));
        }
        return r;
      },
      // As a browser does: the registration with the longest scope the address is under.
      getRegistration: async (url: string) => [...registrations.values()].filter((r) => url.startsWith(new URL(r.scope).pathname)).sort((a, b) => b.scope.length - a.scope.length)[0],
    },
  };
  return { browser: browser as unknown as PushBrowser, registrations };
}

const vapid = toBase64url(new Uint8Array([4, 1, 2, 3]));

test("each machine has a subscription and a worker of its own, and turning one off leaves the others", async () => {
  const { browser, registrations } = fakeBrowser();
  const storage = memoryStorage();
  const one = await subscribe(browser, vapid, "one", storage);
  const two = await subscribe(browser, toBase64url(new Uint8Array([4, 9])), "two", storage);
  assert.notEqual(one, two, "a machine on another relay is no trouble");
  assert.deepEqual([...registrations.keys()], [pushScope("one"), pushScope("two")]);
  await unsubscribe(browser, "one", storage);
  assert.deepEqual([...registrations.keys()], [pushScope("two")]);
  assert.ok(registrations.get(pushScope("two"))!.sub);
});

test("a machine's notifications are cleared, and no other machine's", async () => {
  const { browser, registrations } = fakeBrowser();
  const storage = memoryStorage();
  await subscribe(browser, vapid, "one", storage);
  await subscribe(browser, vapid, "two", storage);
  await clearNotices(browser, "two");
  assert.deepEqual(registrations.get(pushScope("one"))!.closed, []);
  assert.deepEqual(registrations.get(pushScope("two"))!.closed, ["waiting"]);
});

test("on connecting, the host is handed the browser's current address, a new one if the old ended, and the worker from before scopes goes", async () => {
  const { browser, registrations } = fakeBrowser();
  const storage = memoryStorage();
  await browser.serviceWorker.register("/sw.js", { scope: "/" });
  const sent: string[] = [];
  const device = { id: "d1", name: "phone", kinds: { waiting: true, finished: true, error: false } };
  let devices = [device];
  const host = { status: async () => ({ key: vapid, self: "d1", devices }), subscribe: async (endpoint: string) => void sent.push(endpoint) };
  // Subscribed before machines had scopes: the host holds this device.
  assert.equal(await syncPush(browser, host, "m1", storage, "granted"), undefined);
  assert.ok(!registrations.has("/"), "the old worker is gone");
  const first = registrations.get(pushScope("m1"))!.sub!.endpoint;
  assert.deepEqual(sent, [first]);
  // The browser ended it, and the host dropped the device when a push failed.
  registrations.get(pushScope("m1"))!.sub = null;
  devices = [];
  await syncPush(browser, host, "m1", storage, "granted");
  assert.equal(sent.length, 2);
  assert.notEqual(sent[1], first);
  // Notifications blocked since: the person is told, and the page stops asking.
  const said = await syncPush(browser, host, "m1", storage, "denied");
  assert.match(said ?? "", /blocks notifications/);
  assert.equal(await syncPush(browser, host, "m1", storage, "granted"), undefined);
  assert.equal(sent.length, 2, "nothing is subscribed once push was turned off");
});

test("a tap tells an open window, the phone's first, or opens one marked as from a push", async () => {
  const handlers = new Map<string, (e: unknown) => void>();
  type Win = { kind: string; taps: number; focused: boolean; postMessage(m: unknown, ports?: MessagePort[]): void; focus(): Promise<void> };
  let windows: Win[] = [];
  const opened: string[] = [];
  runInNewContext(source, {
    self: {
      addEventListener: (name: string, h: (e: unknown) => void) => handlers.set(name, h),
      skipWaiting: () => {},
      clients: { matchAll: async () => windows, openWindow: async (url: string) => void opened.push(url) },
      registration: { scope: "https://app.example/push/m1/" },
    },
    URL,
    setTimeout,
    clearTimeout,
    MessageChannel,
  });
  // A window answers the question as its client would; "old" is a page from
  // before it, which does not answer.
  const win = (kind: string): Win => ({
    kind,
    taps: 0,
    focused: false,
    postMessage(m, ports) {
      if (m === tapMessage + ":m1") this.taps++;
      else if (m === askMessage && kind !== "old") ports![0]!.postMessage(kind);
    },
    async focus() {
      this.focused = true;
    },
  });
  const tap = async () => {
    let done: Promise<unknown> = Promise.resolve();
    handlers.get("notificationclick")!({ notification: { close: () => {} }, waitUntil: (p: Promise<unknown>) => (done = p) });
    await done;
  };
  await tap();
  assert.deepEqual(opened, ["/?from=push&machine=m1"]);

  const desk = win("desk"), phone = win("phone");
  windows = [desk, phone];
  await tap();
  assert.ok(phone.taps === 1 && phone.focused && desk.taps === 0 && !desk.focused, "the phone window is told");

  const only = win("desk");
  windows = [only];
  await tap();
  assert.ok(only.taps === 1 && only.focused, "a desk window alone is told");

  const old = win("old");
  windows = [old];
  await tap();
  assert.ok(old.taps === 1 && old.focused, "a window that does not answer is told once the wait is over");
  assert.equal(opened.length, 1);
});

test("a window answers which client it shows", () => {
  const listeners: ((e: { data: unknown; ports: { postMessage(m: unknown): void }[] }) => void)[] = [];
  const sw = { addEventListener: (_: string, l: (typeof listeners)[0]) => listeners.push(l), removeEventListener: () => {} };
  const nav = Object.getOwnPropertyDescriptor(globalThis, "navigator");
  Object.defineProperty(globalThis, "navigator", { value: { serviceWorker: sw }, configurable: true });
  try {
    let phone = true;
    answerAsks(() => phone);
    const said: unknown[] = [];
    const ask = () => listeners[0]!({ data: askMessage, ports: [{ postMessage: (m) => said.push(m) }] });
    ask();
    phone = false;
    ask();
    listeners[0]!({ data: tapMessage, ports: [{ postMessage: (m) => said.push(m) }] });
    assert.deepEqual(said, ["phone", "desk"]);
  } finally {
    if (nav) Object.defineProperty(globalThis, "navigator", nav);
    else delete (globalThis as { navigator?: unknown }).navigator;
  }
});

test("the phone takes the push mark out of the address, and opens the one session waiting", () => {
  const urls: string[] = [];
  assert.equal(takePushTap({ pathname: "/", search: "?from=push", hash: "#k" }, (u) => urls.push(u)), true);
  assert.equal(takePushTap({ pathname: "/", search: "?fake=1&from=push", hash: "" }, (u) => urls.push(u)), true);
  assert.equal(takePushTap({ pathname: "/", search: "", hash: "" }, (u) => urls.push(u)), false);
  assert.deepEqual(urls, ["/#k", "/?fake=1"]);
  const s = (id: string, state: Session["state"]) => ({ id, state }) as Session;
  assert.deepEqual(tapTarget([s("a", "working"), s("b", "waiting")]), { kind: "session", sessionId: "b" });
  assert.equal(tapTarget([s("a", "waiting"), s("b", "waiting")]), undefined);
  assert.equal(tapTarget([]), undefined);
});

test("with nothing waiting, a tap opens the helper that just finished on its branch, or the team for several", () => {
  const now = Date.parse("2026-12-12T10:00:00Z");
  const ago = (minutes: number) => new Date(now - minutes * 60_000).toISOString();
  const s = (id: string, state: Session["state"], extra: Partial<Session> = {}) => ({ id, state, stateSince: ago(1), ...extra }) as Session;
  const fix = s("fix", "finished", { parentId: "lead" });
  const docs = s("docs", "finished", { parentId: "lead", stateSince: ago(3) });
  const old = s("old", "finished", { parentId: "lead", stateSince: ago(60) });
  assert.deepEqual(tapTarget([s("lead", "working"), fix, old], now), { kind: "branch", sessionId: "fix" });
  assert.deepEqual(tapTarget([s("lead", "working"), fix, docs, old], now), { kind: "team" });
  // A session waiting comes first, and a helper finished long ago is no news.
  assert.deepEqual(tapTarget([fix, s("ask", "waiting")], now), { kind: "session", sessionId: "ask" });
  assert.equal(tapTarget([old, s("lead", "finished")], now), undefined);
});

test("a tap names the machine whose worker showed it, and a window acts only on its own machine's", () => {
  assert.deepEqual(tapOf(tapMessage + ":m1"), { machine: "m1" });
  assert.deepEqual(tapOf(tapMessage), { machine: undefined });
  assert.equal(tapOf("flockdeck-push-tapped"), undefined);
  assert.deepEqual(pushTapIn("?from=push&machine=m1"), { machine: "m1" });
  assert.equal(pushTapIn("?machine=m1"), undefined);
  assert.ok(tapIsFor({ machine: "m1" }, "m1") && tapIsFor({}, "m1") && tapIsFor({ machine: "m1" }, undefined));
  assert.ok(!tapIsFor({ machine: "m2" }, "m1"));
  const urls: string[] = [];
  takePushTap({ pathname: "/", search: "?from=push&machine=m1", hash: "" }, (u) => urls.push(u));
  assert.deepEqual(urls, ["/"]);
});

test("a browser without push says what to do: on an iPhone or iPad, open Flockdeck from the Home Screen", () => {
  const home = /Add to Home Screen, and open Flockdeck from there\.$/;
  assert.match(noPushText({ platform: "iPhone", touchPoints: 5, standalone: false }), home);
  // An iPad says it is a Mac, and has a touch screen.
  assert.match(noPushText({ platform: "MacIntel", touchPoints: 5, standalone: false }), home);
  assert.equal(noPushText({ platform: "MacIntel", touchPoints: 0, standalone: false }), "This browser does not support push notifications.");
  assert.equal(noPushText({ platform: "iPhone", touchPoints: 5, standalone: true }), "This browser does not support push notifications.");
});

test("a remote window clears its machine's notifications once nothing there waits and the page is in view, and hands the host its address on connecting", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Asks", { state: "waiting", waitingFor: "permission", tool: "Bash" });
  host.push = { key: vapid, self: "d1", devices: [{ id: "d1", name: "phone", kinds: { waiting: true, finished: false, error: true } }] };
  const app = new Controller(createClient(host.connect, { backoff: [600] }), memoryStorage());
  app.notifier = { ...app.notifier, permission: () => "granted" };
  const { browser, registrations } = fakeBrowser();
  const page = Object.assign(new EventTarget(), { visibilityState: "hidden" as DocumentVisibilityState });
  const stop = watchPush(app, "m1", browser, page as unknown as Document);
  const closed = () => registrations.get(pushScope("m1"))?.closed ?? [];
  await until(() => host.calls.some((c) => c.method === "push.subscribe") && !!app.state.sessions);
  assert.deepEqual(closed(), [], "a session still waits");
  host.setSession(s.id, { state: "working", waitingFor: undefined });
  await settle();
  assert.deepEqual(closed(), [], "the page is not in view: the person has not seen it");
  page.visibilityState = "visible";
  page.dispatchEvent(new Event("visibilitychange"));
  await until(() => closed().length === 1);
  stop();
  app.dispose();
  app.transport.close();
});

test("a window tells the host which sessions it has on screen, and none while the page is out of view", async () => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Asks", { state: "waiting", waitingFor: "permission", tool: "Bash" });
  const app = new Controller(createClient(host.connect, { backoff: [600] }), memoryStorage());
  app.showing = () => [s.id];
  const page = Object.assign(new EventTarget(), { visibilityState: "visible" as DocumentVisibilityState });
  const stop = reportShowing(app, page as unknown as Document);
  await until(() => host.showing?.[0] === s.id);
  page.visibilityState = "hidden";
  page.dispatchEvent(new Event("visibilitychange"));
  await until(() => host.showing?.length === 0);
  const sent = host.calls.filter((c) => c.method === "push.showing").length;
  app.store.set({ cursor: { line: 2, col: 1 } });
  await settle();
  assert.equal(host.calls.filter((c) => c.method === "push.showing").length, sent, "nothing new, nothing sent");
  stop();
  app.dispose();
  app.transport.close();
});

test("a worker scope is only ever under /push/, for a base64url machine id", () => {
  assert.equal(pushScope("aB3_-x"), "/push/aB3_-x/");
  for (const bad of ["..", "../x", "a/b", "a?b", "a%2fb", ""]) assert.throws(() => pushScope(bad), bad);
});

test("forgetting a machine has its host drop the subscription first, and goes on if the host cannot", async () => {
  const { browser, registrations } = fakeBrowser();
  const storage = memoryStorage();
  await subscribe(browser, vapid, "one", storage);
  const order: string[] = [];
  const sub = registrations.get(pushScope("one"))!.sub!;
  const ended = sub.unsubscribe.bind(sub);
  sub.unsubscribe = async () => (order.push("browser"), ended());
  await forgetPush(browser, "one", storage, { unsubscribe: async () => void order.push("host") });
  assert.deepEqual(order, ["host", "browser"]);
  assert.equal(registrations.size, 0);

  await subscribe(browser, vapid, "two", storage);
  await forgetPush(browser, "two", storage, { unsubscribe: () => Promise.reject(new Error("gone")) });
  assert.equal(registrations.size, 0, "a host that refuses does not keep the browser subscribed");
});
