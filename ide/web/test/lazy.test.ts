// A view whose code loads the first time it shows.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { existsSync } from "node:fs";
import { dirname, join } from "node:path";
import { lazy } from "../src/app/lazy.tsx";
import { entryOf, offerReload, pageUpdated } from "../src/app/updated.ts";
import { bootRemote } from "../src/pair/boot.ts";
import { button, mount, settled, until, window } from "./dom.ts";
import { readWebFile } from "./webfiles.ts";

const Greeting = (p: { name: string }) => h("p", null, `Hello ${p.name}`);

test("a slow view says it is loading, as a status, and then shows with its props", { timeout: 20000 }, async (t) => {
  let done!: () => void;
  const View = lazy(() => new Promise<typeof Greeting>((resolve) => (done = () => resolve(Greeting))), "Loading greeting...");
  const view = await mount(h(View, { name: "Ada" }));
  t.after(() => view.unmount());
  // Nothing at first, so a fast load shows no flash.
  assert.equal(view.root.textContent, "");
  await until(() => !!view.root.querySelector("[role=status]"));
  assert.equal(view.root.querySelector("[role=status]")?.textContent, "Loading greeting...");
  await settled(() => done());
  assert.equal(view.root.textContent, "Hello Ada");
});

test("a view that fails to load offers Try again, which loads it", { timeout: 20000 }, async (t) => {
  let tries = 0;
  const View = lazy(() => (++tries === 1 ? Promise.reject(new Error("offline")) : Promise.resolve(Greeting)));
  const view = await mount(h(View, { name: "Ada" }));
  t.after(() => view.unmount());
  await until(() => view.root.textContent?.includes("did not load") ?? false);
  await settled(() => button(view.root, "Try again").click());
  await until(() => view.root.textContent === "Hello Ada");
  assert.ok(tries === 2);
});

test("a view that fails to load because Flockdeck was updated since the page opened says to reload, not to try again", { timeout: 20000 }, async (t) => {
  let tries = 0;
  // The old page's chunk is gone from the server.
  const View = lazy<{ name: string }>(() => (tries++, Promise.reject(new Error("404"))), "Loading...", async () => true);
  const view = await mount(h(View, { name: "Ada" }));
  t.after(() => view.unmount());
  await until(() => view.root.textContent?.includes("Reload") ?? false);
  assert.match(view.root.textContent!, /^Flockdeck was updated since this page opened\. Reload the page to open this view\./);
  assert.ok(!view.root.textContent!.includes("Try again"));
  assert.ok(tries === 1);
});

test("the page is out of date when the page the server sends now starts other code than this one", async () => {
  const page = (src: string) => `<!doctype html><html><head><script type="module" crossorigin src="${src}"></script></head></html>`;
  const running = "/assets/index-AAAAAAAA.js";
  assert.equal(await pageUpdated(async () => page("/assets/index-BBBBBBBB.js"), running), true);
  assert.equal(await pageUpdated(async () => page(running), running), false);
  // Nothing learned is not an update: the connection may be down.
  assert.equal(await pageUpdated(async () => Promise.reject(new Error("offline")), running), false);
  assert.equal(await pageUpdated(async () => "<!doctype html>", running), false);
  assert.equal(await pageUpdated(async () => page("/assets/index-BBBBBBBB.js"), undefined), false);
});

test("the code a page runs is the module its document starts", () => {
  const doc = new window.DOMParser().parseFromString(`<html><head><script type="module" crossorigin src="/assets/index-AAAAAAAA.js"></script></head></html>`, "text/html");
  assert.equal(entryOf(doc), "/assets/index-AAAAAAAA.js");
});

test("the remote client's code that fails to load after an update says to reload", async () => {
  const root = document.createElement("div");
  let reloads = 0;
  await bootRemote(root, () => Promise.reject(new Error("404")), async () => true, () => reloads++);
  assert.match(root.textContent!, /^Flockdeck was updated since this page opened\. Reload the page to continue\./);
  button(root, "Reload").click();
  assert.ok(reloads === 1);
});

test("the remote client's code that fails to load otherwise says so, and Try again reloads the page", async () => {
  // A browser may keep a failed import, so loading it again in the same page can fail again.
  const root = document.createElement("div");
  let tries = 0;
  let reloads = 0;
  await bootRemote(root, async () => {
    tries++;
    throw new Error("offline");
  }, async () => false, () => reloads++);
  assert.match(root.textContent!, /^This page did not load\. Check that this device is online, then try again\./);
  button(root, "Try again").click();
  assert.ok(reloads === 1 && tries === 1);
});

test("once loaded, the next view of its kind shows at once", { timeout: 20000 }, async (t) => {
  let loads = 0;
  const View = lazy(() => (loads++, Promise.resolve(Greeting)));
  const first = await mount(h(View, { name: "Ada" }));
  t.after(() => first.unmount());
  await until(() => first.root.textContent === "Hello Ada");
  const second = await mount(h(View, { name: "Grace" }));
  t.after(() => second.unmount());
  assert.equal(second.root.textContent, "Hello Grace");
  assert.ok(loads === 1);
});

/** The source files path imports statically, path included: what loads with it in one chunk. */
function staticImports(path: string, seen = new Set<string>()): Set<string> {
  if (seen.has(path)) return seen;
  seen.add(path);
  const code = readWebFile(path).replace(/\/\*[\s\S]*?\*\//g, "");
  for (const m of code.matchAll(/^\s*(?:import|export)\s+(?!type\b)(?:[^;"]*?\sfrom\s+)?"(\.[^"]+)"/gm)) {
    const target = join(dirname(path), m[1]!).replaceAll("\\", "/");
    if (existsSync(join(process.cwd(), target)) && /\.tsx?$/.test(target)) staticImports(target, seen);
  }
  return seen;
}

test("the start of the app, local or remote, does not carry the desktop window", () => {
  const local = staticImports("src/main.tsx");
  const remote = staticImports("src/pair/start.tsx");
  // The walk follows imports: the phone's lazy shell is reached from both.
  assert.ok(local.has("src/phone/app/Adaptive.tsx") && remote.has("src/phone/app/Adaptive.tsx"), "the walk reaches Adaptive");
  for (const start of [local, remote]) {
    assert.ok(!start.has("src/app/Shell.tsx"), "the desktop window loads when it first shows");
    assert.ok(!start.has("src/phone/app/PhoneShell.tsx"), "the phone's window loads when it first shows");
  }
});

test("the phone starts with its sessions tab, and loads the other tabs when first shown", () => {
  const start = staticImports("src/phone/app/PhoneShell.tsx");
  assert.ok(start.has("src/phone/sessions/Roster.tsx"), "the walk reaches the sessions tab");
  for (const later of ["src/phone/start/Start.tsx", "src/phone/review/Review.tsx", "src/phone/files/File.tsx", "src/phone/files/Search.tsx", "src/phone/more/More.tsx", "src/review/BranchSummary.tsx", "src/phone/cards/Cards.tsx"]) {
    assert.ok(!start.has(later), `${later} loads when first shown`);
  }
});

test("no part of the phone carries the desktop window's models, which come with the desktop window", () => {
  const desk = ["src/desk/desk.ts", "src/debug/debug.ts", "src/testing/tests.ts", "src/editor/lsp/model.ts", "src/runs/runs.ts", "src/templates/model.ts", "src/nav/nav.ts"];
  const phone = ["src/main.tsx", "src/phone/app/PhoneShell.tsx", "src/phone/start/Start.tsx", "src/phone/review/Review.tsx", "src/phone/files/File.tsx", "src/phone/files/Search.tsx", "src/phone/more/More.tsx"];
  for (const start of phone) {
    const walk = staticImports(start);
    for (const model of desk) assert.ok(!walk.has(model), `${start} does not load ${model}`);
  }
  assert.ok(staticImports("src/app/Shell.tsx").has("src/desk/desk.ts"), "the desktop window brings the desk");
});

test("a window shown again offers a reload once Flockdeck is updated, once, and reloads only when asked", async () => {
  let out = false;
  const said: { label: string; run: () => void }[] = [];
  let reloads = 0;
  const check = offerReload((_, action) => said.push(action), () => reloads++, async () => out);
  await check();
  assert.equal(said.length, 0, "no update yet");
  out = true;
  await Promise.all([check(), check()]);
  await check();
  assert.equal(said.length, 1, "one notice");
  assert.equal(reloads, 0, "it does not reload by itself");
  said[0].run();
  assert.equal(reloads, 1);
});
