import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { runInNewContext } from "node:vm";
import { memoryStorage } from "../src/app/controller.ts";
import { subscribe, unsubscribe, type PushBrowser } from "../src/notify/push.ts";
import { toBase64url } from "../src/net/remote/text.ts";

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
