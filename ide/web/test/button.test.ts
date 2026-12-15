// A disabled Button stays where the keyboard can reach it, says why, and does nothing.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { Button } from "../src/controls/Button.tsx";
import { button, mount, settled } from "./dom.ts";

test("a button with a reason can take the focus, is described by the reason, and a click does nothing", async (t) => {
  let clicks = 0;
  const view = await mount(h(Button, { disabledReason: "No project is open", onClick: () => clicks++, children: "Start session" }));
  t.after(() => view.unmount());
  const b = button(view.root, "Start session");
  assert.equal(b.disabled, false, "a disabled button is skipped by Tab");
  assert.equal(b.getAttribute("aria-disabled"), "true");
  assert.equal(document.getElementById(b.getAttribute("aria-describedby")!)?.textContent, "No project is open");
  assert.equal(b.title, "No project is open");
  b.focus();
  assert.ok(document.activeElement === b, "the keyboard reaches it");
  await settled(() => b.click());
  assert.equal(clicks, 0);
});

test("a disabled submit button sends no form, where an enabled one does", async (t) => {
  let sent = 0;
  const form = (why?: string) =>
    h("form", { onSubmit: (e: Event) => (e.preventDefault(), sent++) }, h(Button, { submit: true, disabledReason: why, children: why ? "Preview" : "Find" }));
  const view = await mount(h("div", null, form("Type what to find"), form()));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Preview").click());
  assert.equal(sent, 0);
  await settled(() => button(view.root, "Find").click());
  assert.equal(sent, 1);
});

test("a busy button is aria-disabled with no reason, and an enabled one acts", async (t) => {
  let clicks = 0;
  const view = await mount(
    h("div", null, h(Button, { busyLabel: "Fetching...", onClick: () => clicks++, children: "Fetch" }), h(Button, { onClick: () => clicks++, children: "Pull" })),
  );
  t.after(() => view.unmount());
  const busy = button(view.root, "Fetching...");
  assert.equal(busy.getAttribute("aria-disabled"), "true");
  assert.equal(busy.getAttribute("aria-busy"), "true");
  assert.equal(busy.getAttribute("aria-describedby"), null);
  await settled(() => busy.click());
  assert.equal(clicks, 0);
  const pull = button(view.root, "Pull");
  assert.equal(pull.getAttribute("aria-disabled"), null);
  await settled(() => pull.click());
  assert.equal(clicks, 1);
});

test("a button's key is in its name and shown on hover, after a hint when it has one, and a reason takes the hover's place", async (t) => {
  const view = await mount(
    h("div", {}, [
      h(Button, { shortcut: "F8", children: "Step over" }),
      h(Button, { label: "Next conflict", shortcut: "Ctrl+F7", children: "Next" }),
      h(Button, { hint: "Run it again", shortcut: "Shift+F10", children: "Rerun" }),
      h(Button, { shortcut: "F7", disabledReason: "The program is not stopped", children: "Step into" }),
    ]),
  );
  t.after(() => view.unmount());
  const b = [...view.root.querySelectorAll("button")];
  assert.deepEqual(b.map((x) => x.getAttribute("aria-label")), ["Step over (F8)", "Next conflict (Ctrl+F7)", "Rerun (Shift+F10)", "Step into (F7)"]);
  assert.deepEqual(b.map((x) => x.title), ["Step over (F8)", "Next conflict (Ctrl+F7)", "Run it again (Shift+F10)", "The program is not stopped"]);
});

test("a busy button counts the seconds once its action passes 5 s, and starts again with the next", async (t) => {
  const { act } = await import("preact/test-utils");
  const { render } = await import("preact");
  t.mock.timers.enable({ apis: ["setTimeout", "setInterval", "Date"] });
  const root = document.createElement("div");
  document.body.appendChild(root);
  t.after(() => (render(null, root), root.remove()));
  const draw = (busy?: string) => act(() => render(h(Button, { busyLabel: busy, children: "Merge" }), root));
  const text = () => root.querySelector("button")!.textContent;
  const wait = (ms: number) => act(() => t.mock.timers.tick(ms));
  await draw("Merging...");
  await wait(4999);
  assert.equal(text(), "Merging...", "a short wait shows the label alone");
  await wait(1);
  assert.equal(text(), "Merging... 5 s");
  await wait(2000);
  assert.equal(text(), "Merging... 7 s");
  await draw(undefined);
  assert.equal(text(), "Merge");
  await draw("Merging...");
  assert.equal(text(), "Merging...", "the next action counts from its own start");
});
