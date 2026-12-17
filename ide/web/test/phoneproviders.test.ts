// The phone brought up to the desk's providers: a session started on one from
// Start, the provider marked on the rows and the open session, and, for an
// Owner, the providers themselves in More.
import { button, isOff, mount, settled, until } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import type { Role } from "../../proto/ts/proto.ts";
import { App } from "../src/app/ctx.ts";
import { Controller } from "../src/app/controller.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { createNav } from "../src/phone/app/nav.ts";
import { Frame } from "../src/phone/app/PhoneShell.tsx";
import { More } from "../src/phone/more/More.tsx";
import { Roster } from "../src/phone/sessions/Roster.tsx";
import { Start } from "../src/phone/start/Start.tsx";
import { Team } from "../src/phone/team/Team.tsx";
import { ProviderBadge } from "../src/providers/ProviderBadge.tsx";

const local = { id: "loc", name: "Local", kind: "custom" as const, baseUrl: "http://127.0.0.1:8080", model: "qwen3-coder" };
const ollama = { id: "oll", name: "Ollama", kind: "ollama" as const, model: "qwen3:30b", port: 11435 };

/** A phone connected to a host with project orchard, as an Owner unless role says. */
async function phone(t: { after(f: () => unknown): void }, role: Role = "owner") {
  const host = new FakeHost();
  host.role = role;
  const p = host.addProject("orchard", "/work/orchard");
  const app = new Controller(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  return { host, p, app };
}

/** The field labelled label, which must be there. */
function field<T extends HTMLElement = HTMLInputElement>(root: ParentNode, label: string): T {
  const l = [...root.querySelectorAll("label")].find((x) => x.textContent === label);
  if (!l) throw new Error(`no field "${label}"`);
  return root.querySelector<T>(`[id="${l.getAttribute("for")}"]`)!;
}

const type = (el: HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement, value: string) =>
  settled(() => {
    el.value = value;
    el.dispatchEvent(new Event("input", { bubbles: true }));
  });

const hasLabel = (root: ParentNode, label: string) => [...root.querySelectorAll("label")].some((l) => l.textContent === label);

test("the phone's Start picks a provider beside the model, takes a model id for it with the server's list, and starts on it", { timeout: 20000 }, async (t) => {
  const { host, app } = await phone(t);
  host.providers = [local, ollama];
  host.providerStates.set("oll", { id: "oll", state: "ready", vram: 18 * 2 ** 30 });
  await until(() => !!app.state.projectId);
  const view = await mount(h(App.Provider, { value: app }, h(Start, { onStarted: () => {} })));
  t.after(() => view.unmount());
  await until(() => hasLabel(view.root, "Provider"));
  assert.equal(field(view.root, "Model").tagName, "SELECT", "Claude's models on Anthropic");

  await type(field<HTMLSelectElement>(view.root, "Model"), "opus");
  await type(field<HTMLSelectElement>(view.root, "Provider"), "loc");
  assert.equal(field(view.root, "Model").tagName, "INPUT", "a model id typed for another provider");
  assert.equal(field(view.root, "Model").value, "", "Claude's model is not carried to another server");
  assert.match(view.root.querySelector(".phone-options summary")!.textContent!, /on Local/);
  await settled(() => button(view.root, "List the server's models").click());
  await until(() => !!view.root.querySelector("datalist option[value='glm-4.7-flash']"));
  await type(field(view.root, "Model"), "glm-4.7-flash");
  await settled(() => button(view.root, "Start session").click());
  await until(() => host.sessions.length === 1);
  const start = host.calls.filter((c) => c.method === "sessions.start").at(-1)!.params;
  assert.equal(start.provider, "loc");
  assert.equal(start.model, "glm-4.7-flash");

  await type(field<HTMLSelectElement>(view.root, "Provider"), "oll");
  await until(() => view.root.textContent!.includes("Ollama: Ready, using 18.0 GB of GPU memory"));
});

test("a phone's session rows, team rows and the open session's header name a provider other than Anthropic", { timeout: 20000 }, async (t) => {
  const { host, p, app } = await phone(t);
  host.providers = [local];
  // One start time, so the list keeps them in the order they were added.
  const stateSince = new Date().toISOString();
  const lead = host.addSession(p.id, "On Claude", { provider: "anthropic", stateSince });
  const helper = host.addSession(p.id, "On local", { provider: "loc", parentId: lead.id, stateSince });
  host.team = { helpers: [{ sessionId: helper.id, parentId: lead.id, name: "On local", state: "working", finished: false, readByParent: false }], pending: [] };
  await until(() => app.state.sessions?.length === 2);
  const view = await mount(h(App.Provider, { value: app }, h(Roster, { onOpen: () => {}, onBranch: () => {}, onStart: () => {}, onTeam: () => {} })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelector(".provider-badge")?.textContent === "Local");
  assert.deepEqual([...view.root.querySelectorAll("section .phone-row-text b")].map((b) => b.textContent), ["On Claude", "On localLocal"]);

  const team = await mount(h(App.Provider, { value: app }, h(Team, { onOpen: () => {}, onBranch: () => {}, onReview: () => {}, onBack: () => {} })));
  t.after(() => team.unmount());
  await until(() => team.root.querySelector(".provider-badge")?.textContent === "Local");
  assert.deepEqual([...team.root.querySelectorAll(".phone-row-text b")].map((b) => b.textContent), ["On Claude", "On localLocal"]);

  const head = await mount(h(App.Provider, { value: app }, h(Frame, { nav: createNav(), title: "On local", badge: h(ProviderBadge, { id: "loc" }), children: null })));
  t.after(() => head.unmount());
  await until(() => head.root.querySelector(".phone-head .provider-badge")?.textContent === "Local");
  assert.equal(head.root.querySelector(".phone-head h1")!.textContent, "On local", "the badge is beside the title, not read as part of it");
});

test("an Owner's phone adds a provider from a preset with a token it never shows back, tests it and is told why a removal is refused", { timeout: 20000 }, async (t) => {
  const { host, p, app } = await phone(t);
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
  const view = await mount(h(App.Provider, { value: app }, [h(More, { onWhatsNew: () => {} }), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Claude Code as it is set up on"));

  assert.ok(isOff(button(view.root, "Add provider...")), "a kind is chosen first");
  await type(field<HTMLSelectElement>(view.root, "Add"), "service");
  await settled(() => button(view.root, "Add provider...").click());
  await until(() => hasLabel(document.body, "Token"));
  await type(field(document.body, "Address"), "http://127.0.0.1:8080");
  await type(field(document.body, "Model"), "qwen3-coder");
  assert.equal(field(document.body, "Token").type, "password");
  await type(field(document.body, "Token"), "sk-local");
  await settled(() => button(document.body, "Save").click());
  await until(() => host.providers.length === 1);
  const saved = host.providers[0]!;
  assert.equal(host.providerTokens.get(saved.id), "sk-local");
  await until(() => view.root.textContent!.includes("http://127.0.0.1:8080"));
  assert.ok(
    [...field<HTMLSelectElement>(view.root, "Provider for new sessions").options].some((o) => o.textContent === "Anthropic-compatible service"),
    "the project can be set to it at once",
  );

  await settled(() => [...view.root.querySelectorAll<HTMLButtonElement>("button.phone-row")].find((b) => b.textContent!.includes("Anthropic-compatible service"))!.click());
  host.unreachable.add(saved.id);
  await settled(() => button(view.root, "Test").click());
  await until(() => view.root.textContent!.includes("is not reachable at http://127.0.0.1:8080"));

  await settled(() => button(view.root, "Edit").click());
  await until(() => hasLabel(document.body, "Token"));
  assert.equal(field(document.body, "Token").value, "", "the kept token is not sent back");
  assert.ok(document.body.textContent!.includes("A token is kept"));
  await settled(() => button(document.body, "Cancel").click());

  host.projects.find((x) => x.id === p.id)!.provider = saved.id;
  await settled(() => [...view.root.querySelectorAll<HTMLButtonElement>("button.phone-row")].find((b) => b.textContent!.includes("Anthropic-compatible service"))!.click());
  await settled(() => button(view.root, "Remove...").click());
  await until(() => !!app.state.dialog);
  await settled(() => button(document.body, "Remove").click());
  await until(() => document.body.textContent!.includes("is used by the project orchard. Choose another provider for it first"));
  assert.equal(host.providers.length, 1);
});

test("an Owner's phone downloads a local model only on a click and follows it, and sets the project's provider", { timeout: 20000 }, async (t) => {
  const { host, p, app } = await phone(t);
  host.providers = [ollama];
  host.providerStates.set("oll", { id: "oll", state: "refused", reason: "the model is not downloaded: qwen3:30b" });
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
  const view = await mount(h(App.Provider, { value: app }, h(More, { onWhatsNew: () => {} })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Not running: the model is not downloaded"));
  assert.ok(!host.calls.some((c) => c.method === "providers.pull"), "nothing is downloaded unasked");

  await settled(() => [...view.root.querySelectorAll<HTMLButtonElement>("button.phone-row")].find((b) => b.textContent!.includes("Ollama"))!.click());
  await settled(() => button(view.root, "Download model").click());
  await until(() => host.calls.some((c) => c.method === "providers.pull" && c.params.id === "oll"));
  await settled(() => host.setProviderStatus({ id: "oll", state: "downloading", completed: 2 * 2 ** 30, total: 8 * 2 ** 30 }));
  await until(() => view.root.textContent!.includes("Downloading the model: 2.0 GB of 8.0 GB"));
  await settled(() => button(view.root, "Close").click());

  await type(field<HTMLSelectElement>(view.root, "Provider for new sessions"), "oll");
  await until(() => host.calls.some((c) => c.method === "settings.setProvider"));
  assert.deepEqual(host.calls.find((c) => c.method === "settings.setProvider")!.params, { projectId: p.id, provider: "oll" });
  await until(() => app.project?.provider === "oll");
});

test("a watching phone's More has no providers and does not ask the host for them", { timeout: 20000 }, async (t) => {
  const { host, app } = await phone(t, "watch");
  host.providers = [local];
  await until(() => app.state.conn.status === "connected" && app.watchOnly);
  const view = await mount(h(App.Provider, { value: app }, h(More, { onWhatsNew: () => {} })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Devices"));
  await settled();
  assert.ok(!view.root.textContent!.includes("Providers"));
  assert.ok(!host.calls.some((c) => c.method.startsWith("providers.")));
});

test("an Owner's phone sets what the project and its roles run on, in More under the project, with the desk's calls", { timeout: 20000 }, async (t) => {
  const { host, p, app } = await phone(t);
  host.providers = [ollama];
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
  const view = await mount(h(App.Provider, { value: app }, h(More, { onWhatsNew: () => {} })));
  t.after(() => view.unmount());
  await until(() => hasLabel(view.root, "Model for new sessions") && view.root.textContent!.includes("role, runs on"));
  assert.ok([...view.root.querySelectorAll("h2")].some((x) => x.textContent === "orchard"));

  await type(field<HTMLSelectElement>(view.root, "Model for new sessions"), "opus");
  await until(() => app.project?.model === "opus");
  assert.deepEqual(host.calls.find((c) => c.method === "settings.setModel")!.params, { projectId: p.id, model: "opus" });

  await settled(() => [...view.root.querySelectorAll<HTMLButtonElement>("button.phone-row")].find((b) => b.textContent!.startsWith("worker"))!.click());
  await until(() => hasLabel(document.body, "Provider"));
  await type(field<HTMLSelectElement>(document.body, "Provider"), "oll");
  await settled(() => button(document.body, "Save").click());
  const worker = () => host.roles.find((r) => r.id === "worker")!;
  await until(() => worker().provider === "oll");
  assert.match(worker().briefing, /^Do the one task you were given/, "the rest of the role is kept");
  await until(() => view.root.textContent!.includes("role, runs on Ollama"));
});

test("a watching phone sees what the project runs on, and that only an Owner device can change it", { timeout: 20000 }, async (t) => {
  const { host, p, app } = await phone(t, "watch");
  host.projects.find((x) => x.id === p.id)!.model = "opus";
  await until(() => app.state.conn.status === "connected" && app.watchOnly && !!app.state.projectId);
  const view = await mount(h(App.Provider, { value: app }, h(More, { onWhatsNew: () => {} })));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("New sessions run on"));
  assert.ok(view.root.textContent!.includes("New sessions run on Anthropic, the model opus."));
  assert.ok(view.root.textContent!.includes("Only an Owner device can do this: change what it runs on."));
  assert.ok(!hasLabel(view.root, "Model for new sessions"));
  assert.ok(!host.calls.some((c) => c.method === "team.roles.list"));
});
