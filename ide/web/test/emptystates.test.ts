// A list that a filter or search left empty offers the one way back to
// everything, as a button beside what it says.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { GitLogTab } from "../src/gitlog/GitLog.tsx";
import { ProblemsView } from "../src/editor/lsp/Problems.tsx";
import { SessionsTool } from "../src/sessions/Sessions.tsx";
import { button, mount, settled, until, window } from "./dom.ts";

async function desk(t: { after(f: () => unknown): void }, files: Record<string, string> = {}) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard", files);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
  return { host, p, app };
}

const type = (root: ParentNode, label: string, value: string) =>
  settled(() => {
    const l = [...root.querySelectorAll("label")].find((x) => x.textContent === label)!;
    const input = root.querySelector<HTMLInputElement>(`[id="${l.getAttribute("for")}"]`)!;
    input.value = value;
    input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });

test("a git log filtered to nothing offers Clear filters, which lists the commits again", { timeout: 20000 }, async (t) => {
  const { host, app } = await desk(t);
  host.commits = [{ id: "3f9c1a2", parents: ["1"], author: "Claude", email: "", date: "2026-03-01T10:00:00Z", subject: "Return the failing field" }];
  const view = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Return the failing field"));
  await type(view.root, "Filter by path", "nowhere");
  await until(() => view.root.textContent!.includes("No commit matches."));
  await settled(() => button(view.root, "Clear filters").click());
  await until(() => view.root.textContent!.includes("Return the failing field"));
});

test("Problems with every kind hidden offers Show every kind, and with none says what it lists", { timeout: 20000 }, async (t) => {
  const { host, p, app } = await desk(t, { "a.ts": "a\n" });
  const view = await mount(h(App.Provider, { value: app }, h(ProblemsView, {})));
  t.after(() => view.unmount());
  assert.ok(view.root.textContent!.includes("No problems. The language servers report errors and warnings in open files here."));
  app.desk.lsp.store.set({ problemsShown: [] });
  await settled(() =>
    host.emit("lsp.diagnostics", { projectId: p.id, checkout: "", language: "typescript", path: "a.ts", diagnostics: [{ range: { start: { line: 0, character: 0 }, end: { line: 0, character: 1 } }, severity: 1, message: "wrong" }] }),
  );
  await until(() => view.root.textContent!.includes("No problems of the kinds shown"));
  await settled(() => button(view.root, "Show every kind").click());
  await until(() => view.root.textContent!.includes("wrong"));
});

test("a conversation search that finds nothing offers Clear search, which lists the earlier conversations", { timeout: 20000 }, async (t) => {
  const { host, app } = await desk(t);
  host.earlier = [{ conversationId: "c1", title: "Fix the login form", updatedAt: "2026-03-01T10:00:00Z" }];
  host.transcripts.set("c1", "the login form");
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await settled(() => button(view.root.querySelector(".seg")!, "Earlier").click());
  await until(() => view.root.textContent!.includes("Fix the login form"));
  await type(view.root, "Search conversations", "zebra");
  await until(() => view.root.textContent!.includes("No conversation says that."));
  await settled(() => button(view.root, "Clear search").click());
  await until(() => view.root.textContent!.includes("Fix the login form"));
});

test("the phone's conversation search that finds nothing offers Clear search too", { timeout: 20000 }, async (t) => {
  const { Start } = await import("../src/phone/start/Start.tsx");
  const { host, app } = await desk(t);
  host.earlier = [{ conversationId: "c1", title: "Fix the login form", updatedAt: "2026-03-01T10:00:00Z" }];
  host.transcripts.set("c1", "the login form");
  const view = await mount(h(App.Provider, { value: app }, h(Start, { onStarted: () => {} })));
  t.after(() => view.unmount());
  await settled(() => button(view.root.querySelector(".seg")!, "Earlier").click());
  await until(() => view.root.textContent!.includes("Fix the login form"));
  await type(view.root, "Search conversations", "zebra");
  await until(() => view.root.textContent!.includes("No conversation says that."));
  await settled(() => button(view.root, "Clear search").click());
  await until(() => view.root.textContent!.includes("Fix the login form"));
});

test("an audit log filtered to nothing offers Clear filters", { timeout: 20000 }, async (t) => {
  const { AuditLog } = await import("../src/settings/AuditLog.tsx");
  const { host, app } = await desk(t);
  host.audit = [{ time: "2026-03-01T10:00:00Z", deviceId: "d1", action: "session.start", target: "Fix the form", outcome: "ok" }];
  const view = await mount(h(App.Provider, { value: app }, h(AuditLog, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Fix the form"));
  await settled(() => {
    const input = view.root.querySelector<HTMLInputElement>("input[aria-label=Filter]")!;
    input.value = "zebra";
    input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await until(() => view.root.textContent!.includes("No events match."));
  await settled(() => button(view.root, "Clear filters").click());
  await until(() => view.root.textContent!.includes("Fix the form"));
});
