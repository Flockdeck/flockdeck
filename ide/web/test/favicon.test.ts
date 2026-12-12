import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { followBadge, followFavicon, markFor, markHref } from "../src/app/favicon.ts";
import { createStore } from "../src/app/store.ts";
import type { Session } from "../../proto/ts/proto.ts";

const s = (state: Session["state"]) => ({ state });

test("waiting wins over working, and nothing running is idle", () => {
  assert.equal(markFor(undefined), "idle");
  assert.equal(markFor([s("idle"), s("exited")]), "idle");
  assert.equal(markFor([s("idle"), s("working")]), "working");
  assert.equal(markFor([s("starting")]), "working");
  assert.equal(markFor([s("working"), s("waiting")]), "waiting");
});

test("the icon link follows the sessions", () => {
  const store = createStore<{ sessions: { state: Session["state"] }[] | undefined }>({ sessions: undefined });
  const attrs = new Map([["href", "/icon.svg"]]);
  const link = { getAttribute: (n: string) => attrs.get(n) ?? null, setAttribute: (n: string, v: string) => void attrs.set(n, v) };
  const off = followFavicon(store, link);
  assert.equal(attrs.get("href"), "/icon-idle.svg");
  store.set({ sessions: [s("working")] });
  assert.equal(attrs.get("href"), "/icon.svg");
  store.set({ sessions: [s("working"), s("waiting")] });
  assert.equal(attrs.get("href"), "/icon-waiting.svg");
  off();
  store.set({ sessions: [] });
  assert.equal(attrs.get("href"), "/icon-waiting.svg");
});

test("an installed app's badge counts the sessions waiting, and goes when none is", async () => {
  const store = createStore<{ sessions: { state: Session["state"] }[] | undefined }>({ sessions: undefined });
  const badges: (number | "clear")[] = [];
  const off = followBadge(store, { setAppBadge: async (n) => void badges.push(n), clearAppBadge: async () => void badges.push("clear") });
  store.set({ sessions: [s("waiting"), s("working"), s("waiting")] });
  store.set({ sessions: [s("waiting"), s("idle"), s("waiting")] });
  store.set({ sessions: [s("idle")] });
  off();
  store.set({ sessions: [s("waiting")] });
  assert.deepEqual(badges, ["clear", 2, "clear"], "set only when the count changes, and not once stopped");
  // A browser that refuses is no failure, and one with no badges is left alone.
  followBadge(store, { setAppBadge: () => Promise.reject(new Error("not installed")) })();
  assert.doesNotThrow(() => followBadge(store, {})());
});

test("every icon the page names is in public", () => {
  const pub = new URL("../../../public/", import.meta.url);
  const named = [
    ...Object.values(markHref),
    ...[...readFileSync(new URL("../../../index.html", import.meta.url), "utf8").matchAll(/href="(\/icon[^"]+)"/g)].map((m) => m[1]),
    ...(JSON.parse(readFileSync(new URL("manifest.webmanifest", pub), "utf8")) as { icons: { src: string }[] }).icons.map((i) => i.src),
    ...[...readFileSync(new URL("sw.js", pub), "utf8").matchAll(/"(\/icon[^"]+)"/g)].map((m) => m[1]),
  ];
  for (const href of named) assert.ok(existsSync(new URL(href.slice(1), pub)), href);
});
