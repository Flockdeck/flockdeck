// A view whose code loads the first time it shows.
import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { lazy } from "../src/app/lazy.tsx";
import { button, mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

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
