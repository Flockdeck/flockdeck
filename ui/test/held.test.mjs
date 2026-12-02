// What a window through the relay is offered, off and on the encrypted socket.
import { test } from "node:test";
import assert from "node:assert/strict";
import { render } from "../src/vendor/preact.mjs";
import { html } from "../src/html.js";
import { createDom, install } from "./dom.mjs";
import { Projects } from "../src/shell/Projects.js";
import { Tools } from "../src/drawer/Tools.js";
import { agentMenu } from "../src/shell/panemenus.js";
import { Remote } from "../src/shell/Remote.js";

const settle = () => new Promise((done) => setTimeout(done, 20));

async function drawn(view, fn) {
  const dom = createDom();
  const restore = install(dom);
  const container = dom.document.createElement("div");
  dom.body.appendChild(container);
  try {
    render(view, container);
    await settle();
    await fn(container);
  } finally {
    render(null, container);
    restore();
  }
}

test("browsing and outside folders are offered only when the window is not held", async () => {
  for (const held of [true, false]) {
    const sent = [];
    await drawn(html`<${Projects} open=${[]} recents=${null} browse=${null} root="/r" held=${held} send=${(c) => { sent.push(c.cmd); return true; }} onClose=${() => {}} />`, (c) => {
      assert.equal(!!c.find("#browse-path"), !held);
      assert.equal(!!c.find("#browse-held"), held);
      assert.equal(sent.includes("browse"), !held);
    });
  }
});

test("recording is offered to a relay window only on the encrypted socket, export never", async () => {
  const node = { pane: "p1" };
  const tx = { request: null };
  for (const held of [true, false]) {
    await drawn(html`<${Tools} node=${node} pane=${{}} tx=${tx} remote=${true} held=${held} />`, (c) => {
      assert.equal(!!c.find(".tools-record"), !held);
      assert.equal(c.find(".tools-export"), null);
    });
    const ctx = { remote: true, held, pane: { of: () => ({ node, state: {} }) } };
    const items = agentMenu({ getAttribute: () => "p1" }, ctx);
    assert.equal(items.find((i) => i.action === "recordPane").hidden, held);
    assert.equal(items.find((i) => i.action === "exportTranscript").hidden, true);
  }
});

test("the Remote settings show the unverified code and the command", async () => {
  const secure = { state: "unverified", code: "11111 22222", reason: "not allowed" };
  await drawn(html`<${Remote} status=${null} roster=${null} pair=${null} outcome=${null} remote=${true} held=${true} secure=${secure} send=${() => true} copy=${() => {}} />`, (c) => {
    assert.match(c.textContent, /flockdeck remote verify DEVICE -desk/);
    assert.match(c.textContent, /11111 22222/);
  });
});
