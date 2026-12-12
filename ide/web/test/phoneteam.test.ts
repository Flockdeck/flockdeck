// The phone's team: helpers under the session that started them, what each
// is doing and returned, the way to a helper's branch and merge, and a push
// tap that opens the helper that has just finished.
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { Helper } from "../../proto/ts/proto.ts";
import { Controller } from "../src/app/controller.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { PhoneShell } from "../src/phone/app/PhoneShell.tsx";
import { teamText } from "../src/phone/team/model.ts";
import { button, mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

const helper = (sessionId: string, parentId: string, patch: Partial<Helper> = {}): Helper => ({ sessionId, parentId, name: sessionId, state: "working", finished: false, readByParent: false, ...patch });

function team() {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const lead = host.addSession(p.id, "Lead", { state: "working" });
  const fix = host.addSession(p.id, "fix-flag", { parentId: lead.id, checkout: "/w/fix", state: "finished", filesTouched: ["a.go", "b.go"] });
  host.team = { helpers: [helper(fix.id, lead.id, { name: "fix-flag", finished: true })], pending: [] };
  const app = new Controller(createClient(host.connect), memoryStorage());
  return { host, app, fix };
}

test("the Team entry counts the helpers and those finished", () => {
  assert.equal(teamText([{ finished: true }, { finished: false }]), "Team: 2 helpers, 1 finished");
  assert.equal(teamText([{ finished: false }]), "Team: 1 helper");
});

test("on the phone the team lists helpers under their parent, and a helper's branch has its merge card", { timeout: 20000 }, async (t) => {
  const { app } = team();
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  const text = () => view.root.textContent ?? "";
  await until(() => text().includes("Team: 1 helper, 1 finished"));
  const entry = [...view.root.querySelectorAll<HTMLButtonElement>(".phone-row")].find((b) => b.textContent!.startsWith("Team: 1 helper, 1 finished"))!;
  await settled(() => entry.click());
  await until(() => text().includes("fix-flag") && text().includes("2 files edited"));
  const rows = [...view.root.querySelectorAll<HTMLElement>(".phone-row")];
  const lead = rows.find((r) => r.textContent!.includes("Lead"))!;
  const fix = rows.find((r) => r.textContent!.includes("fix-flag"))!;
  assert.ok(parseInt(fix.style.paddingLeft) > parseInt(lead.style.paddingLeft), "the helper sits under its parent");
  await settled(() => fix.click());
  await settled(() => button(view.root, "Branch and merge").click());
  await until(() => text().includes("Merge into main"));
  assert.ok([...view.root.querySelectorAll("button")].some((b) => b.textContent === "Ask for changes..."));
});

test("a push tap with nothing waiting opens the helper that just finished on its branch", { timeout: 20000 }, async (t) => {
  const { app } = team();
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: true })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelector("h1")?.textContent === "fix-flag on its branch");
  await until(() => (view.root.textContent ?? "").includes("Merge into main"));
});
