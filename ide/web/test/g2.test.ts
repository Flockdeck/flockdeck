import { test } from "node:test";
import assert from "node:assert/strict";
import { cleanName } from "../src/net/remote/text.ts";
import { h } from "preact";
import { render } from "preact-render-to-string";
import { RemoteContext, Sealed, sealedText } from "../src/devices/Remote.tsx";

test("cleanName removes what Go's CleanName removes", () => {
  // Private use, unassigned, replacement, variation selectors, default ignorables.
  for (const c of ["\u{e000}", "\u{378}", "�", "️", "\u{e0100}", "͏", "ㅤ", "ᅟ"]) {
    assert.equal(cleanName(`a${c}b`), "ab", c.codePointAt(0)!.toString(16));
  }
  assert.equal(cleanName("Zoë's 笔记本 #2 😀"), "Zoë's 笔记本 #2 😀");
});

test("a remote window shows both sealed sentences as text", () => {
  const html = render(h(RemoteContext.Provider, { value: { leave() {}, refused: false }, children: h(Sealed, {}) }));
  assert.ok(html.replace(/<[^>]*>/g, "").replaceAll("&#39;", "'").includes(sealedText), html);
});
