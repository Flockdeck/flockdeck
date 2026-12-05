import { test } from "node:test";
import assert from "node:assert/strict";
import { createNav, tabs } from "../src/phone/app/nav.ts";

test("the phone has five tabs and starts on Sessions", () => {
  assert.deepEqual([...tabs], ["sessions", "start", "review", "files", "more"]);
  assert.deepEqual(createNav().get(), { tab: "sessions", screen: undefined });
});
