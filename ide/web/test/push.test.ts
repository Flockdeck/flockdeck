import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { memoryStorage } from "../src/app/storage.ts";
import { noPushText, subscribe, unsubscribe, type PushBrowser } from "../src/notify/push.ts";
import { toBase64url } from "../src/net/remote/text.ts";
import { answerAsks, askMessage, takePushTap, tapMessage, tapTarget } from "../src/phone/app/pushTap.ts";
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
      registration: { showNotification: async (...args: unknown[]) => void shown.push(args) },
    },
  });
  assert.deepEqual([...handlers.keys()].sort(), ["install", "notificationclick", "push"]);
  // Whatever a push claims to carry is never read.
  const hostile = { text: () => "secret project", json: () => ({ title: "secret" }) };
  handlers.get("push")!({ data: hostile, waitUntil: () => {} });
  assert.equal(JSON.stringify(shown), JSON.stringify([["Flockdeck", { body: "Something needs you", tag: "flockdeck-waiting", icon: "/icon-waiting-192.png" }]]));
});

test("the subscription and the worker go with the last machine", async () => {
  const vapid = toBase64url(new Uint8Array([4, 1, 2, 3]));
  let sub: { endpoint: string; options: { applicationServerKey: ArrayBuffer }; unsubscribe(): Promise<boolean> } | null = null;
  let registered = false;
  const registration = {
    pushManager: {
      getSubscription: async () => sub,
      subscribe: async (o: { applicationServerKey: Uint8Array }) =>
        (sub = { endpoint: "https://push.example/e", options: { applicationServerKey: new Uint8Array(o.applicationServerKey).buffer as ArrayBuffer }, unsubscribe: async () => ((sub = null), true) }),
    },
    unregister: async () => ((registered = false), true),
  };
  const browser = {
    serviceWorker: {
      register: async () => ((registered = true), registration),
      getRegistration: async () => (registered ? registration : undefined),
    },
  } as unknown as PushBrowser;
  const storage = memoryStorage();
  assert.equal(await subscribe(browser, vapid, "one", storage), "https://push.example/e");
  await subscribe(browser, vapid, "two", storage);
  await assert.rejects(subscribe(browser, toBase64url(new Uint8Array([4, 9])), "two", storage), /another relay/);
  await unsubscribe(browser, "one", storage);
  assert.ok(registered && sub);
  await unsubscribe(browser, "two", storage);
  assert.ok(!registered && !sub);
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
    },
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
      if (m === tapMessage) this.taps++;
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
  assert.deepEqual(opened, ["/?from=push"]);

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
  assert.equal(tapTarget([s("a", "working"), s("b", "waiting")]), "b");
  assert.equal(tapTarget([s("a", "waiting"), s("b", "waiting")]), undefined);
  assert.equal(tapTarget([]), undefined);
});

test("a browser without push says what to do: on an iPhone or iPad, open Flockdeck from the Home Screen", () => {
  const home = /Add to Home Screen, and open Flockdeck from there\.$/;
  assert.match(noPushText({ platform: "iPhone", touchPoints: 5, standalone: false }), home);
  // An iPad says it is a Mac, and has a touch screen.
  assert.match(noPushText({ platform: "MacIntel", touchPoints: 5, standalone: false }), home);
  assert.equal(noPushText({ platform: "MacIntel", touchPoints: 0, standalone: false }), "This browser does not support push notifications.");
  assert.equal(noPushText({ platform: "iPhone", touchPoints: 5, standalone: true }), "This browser does not support push notifications.");
});
