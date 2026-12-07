import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { h } from "preact";
import { render } from "preact-render-to-string";
import { followFavicon, markFor, markHref } from "../src/app/favicon.ts";
import { createStore } from "../src/app/store.ts";
import { Logo } from "../src/controls/Icon.tsx";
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

test("the toolbar logo is the five-agent mark", () => {
  const html = render(h(Logo, {}));
  assert.equal(html.match(/<circle/g)?.length, 5);
  assert.match(html, /#4FD1DB/);
});
