import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { render } from "preact-render-to-string";
import { Button } from "../src/controls/Button.tsx";
import { Chip, StripeButton } from "../src/controls/Buttons.tsx";
import { Input, Select } from "../src/controls/Field.tsx";
import { Tab } from "../src/controls/Rows.tsx";
import { RemoteConfirm } from "../src/settings/RemoteConfirm.tsx";

test("a disabled button or toolbar chip gives its reason", () => {
  for (const html of [
    render(h(Button, { disabledReason: "No project is open", children: "Start session" })),
    render(h(Chip, { disabledReason: "No project is open", title: "orchard", children: "+ New session" })),
  ]) {
    assert.match(html, /disabled/);
    assert.match(html, /title="No project is open"/);
  }
  assert.doesNotMatch(render(h(Chip, { title: "orchard", children: "orchard" })), /disabled/);
});

test("a busy button is disabled and shows the busy label", () => {
  const html = render(h(Button, { busyLabel: "Fetching...", children: "Fetch" }));
  assert.match(html, /disabled/);
  assert.match(html, />Fetching\.\.\.</);
});

test("an icon button is named", () => {
  const html = render(h(StripeButton, { icon: "files", name: "Files", shortcut: "Alt+1" }));
  assert.match(html, /aria-label="Files \(Alt\+1\)"/);
});

test("a field error is tied to its input", () => {
  const html = render(h(Input, { label: "Branch", value: "main", error: "Taken" }));
  const id = html.match(/aria-describedby="([^"]+)"/)?.[1];
  assert.ok(id);
  assert.ok(html.includes(`id="${id}"`));
  assert.match(html, /aria-invalid="true"/);
});

test("a waiting tab says so in words, and a mark that wants nothing is said quietly", () => {
  const html = render(h(Tab, { title: "Move addresses", selected: false, waiting: true, mark: "waiting" }));
  assert.match(html, /tab-waiting/);
  assert.ok(html.includes('<span class="tab-badge">waiting</span>'));
  const ended = render(h(Tab, { title: "Move addresses", selected: false, mark: "exited" }));
  assert.doesNotMatch(ended, /tab-waiting/);
  assert.ok(ended.includes('<span class="tab-badge muted">exited</span>'));
});

test("a remote access confirmation focuses Cancel, not the action", () => {
  const html = render(h(RemoteConfirm, { title: "Turn remote access off?", action: "Turn off", variant: "primary-danger", onConfirm: () => {}, onCancel: () => {}, children: "x" }));
  assert.match(html, /data-initial-focus[^>]*>Cancel</);
  assert.equal(html.match(/data-initial-focus/g)?.length, 1);
});

test("a select lists choices that share a group under its name, and the others on their own", () => {
  const html = render(
    h(Select, {
      label: "Events",
      value: "b",
      options: [{ value: "", label: "All" }, { value: "a", label: "A", group: "First" }, { value: "b", label: "B", group: "First" }, { value: "c", label: "C", group: "Second" }],
    }),
  );
  assert.match(html, /<select[^>]*><option value>All<\/option><optgroup label="First"><option value="a">A<\/option><option value="b" selected>B<\/option><\/optgroup><optgroup label="Second"><option value="c">C<\/option><\/optgroup><\/select>/);
});

test("a switch or box that cannot be changed for a reason stays in the Tab order and reads why, and a click changes nothing", async (t) => {
  const { mount, settled } = await import("./dom.ts");
  const { Switch, Checkbox } = await import("../src/controls/Toggle.tsx");
  for (const control of [Switch, Checkbox]) {
    const changed: boolean[] = [];
    const view = await mount(h(control, { label: "Allow pairing by email", checked: false, disabledReason: "Turn it on at the machine", onChange: (v: boolean) => changed.push(v) }));
    t.after(() => view.unmount());
    const input = view.root.querySelector<HTMLInputElement>("input")!;
    assert.equal(input.disabled, false, "Tab reaches it");
    assert.equal(input.getAttribute("aria-disabled"), "true");
    assert.equal(document.getElementById(input.getAttribute("aria-describedby")!)?.textContent, "Turn it on at the machine");
    await settled(() => input.click());
    assert.deepEqual(changed, []);
    assert.equal(input.checked, false);
  }
});
