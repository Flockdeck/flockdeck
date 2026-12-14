import "./dom.ts";
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { NewSession } from "../src/sessions/new/NewSession.tsx";
import { SessionsTool } from "../src/sessions/Sessions.tsx";
import { memoryStorage } from "../src/app/storage.ts";
import { ProviderSettings } from "../src/providers/ProviderSettings.tsx";
import { effectiveProvider, parseEnv, providerName } from "../src/providers/model.ts";
import { fakeDesk } from "./fakedesk.ts";
import { deskController } from "./deskapp.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { button, isOff, mount, settled, until, window } from "./dom.ts";

after(() => window.happyDOM.close());

/** The field labelled label, which must be there. */
function field<T extends HTMLElement = HTMLInputElement>(root: HTMLElement, label: string): T {
  const l = [...root.querySelectorAll("label")].find((x) => x.textContent === label);
  if (!l) throw new Error(`no field "${label}"`);
  return root.querySelector<T>(`[id="${l.getAttribute("for")}"]`)!;
}

const type = (el: HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement, value: string) =>
  settled(() => {
    el.value = value;
    el.dispatchEvent(new Event("input", { bubbles: true }));
  });

test("a provider's variables are Claude's own or the few allowed, once each, with no secret among them", () => {
  assert.deepEqual(parseEnv("MAX_THINKING_TOKENS=0\n\n API_TIMEOUT_MS = 60000 \nCLAUDE_CODE_MAX_OUTPUT_TOKENS=8000"), {
    env: [
      { name: "MAX_THINKING_TOKENS", value: "0" },
      { name: "API_TIMEOUT_MS", value: "60000" },
      { name: "CLAUDE_CODE_MAX_OUTPUT_TOKENS", value: "8000" },
    ],
  });
  for (const bad of ["PATH=/tmp", "ANTHROPIC_API_KEY=k", "DISABLE_TELEMETRY", "API_TIMEOUT_MS=1\nAPI_TIMEOUT_MS=2"]) assert.ok("error" in parseEnv(bad), bad);
});

test("a session runs on the provider chosen for it, else its role's, else its project's, else Anthropic", () => {
  assert.equal(effectiveProvider("a", "b", "c"), "a");
  assert.equal(effectiveProvider("", "b", "c"), "b");
  assert.equal(effectiveProvider(undefined, undefined, "c"), "c");
  assert.equal(effectiveProvider("", undefined, undefined), "anthropic");
  assert.equal(providerName([], "gone"), "another provider");
});

test("a service is added from its preset, its token is kept on the host, and a test says when it does not answer", async (t) => {
  const { host, app, done } = await fakeDesk();
  t.after(done);
  const view = await mount(h(App.Provider, { value: app }, h(ProviderSettings, null)));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("tbody tr"));
  assert.ok(isOff(button(view.root, "Add provider...")), "a kind is chosen first");
  await type(field<HTMLSelectElement>(view.root, "Add"), "service");
  await settled(() => button(view.root, "Add provider...").click());
  await until(() => !!document.querySelector("dialog, .dialog"));
  const dialog = document.body;
  assert.equal(field(dialog, "Name").value, "Anthropic-compatible service");
  assert.ok(isOff(button(dialog, "List the server's models")), "nothing to ask before it is saved");
  await type(field(dialog, "Address"), "http://127.0.0.1:8080");
  await type(field(dialog, "Model"), "qwen3-coder");
  await type(field(dialog, "Token"), "sk-local");
  await settled(() => button(dialog, "Save").click());
  await until(() => host.providers.length === 1);
  const saved = host.providers[0]!;
  assert.equal(host.providerTokens.get(saved.id), "sk-local");
  assert.equal(saved.hasToken, true);
  await until(() => view.root.textContent!.includes("http://127.0.0.1:8080"));

  host.unreachable.add(saved.id);
  await settled(() => button(view.root, "Test").click());
  await until(() => view.root.textContent!.includes("is not reachable at http://127.0.0.1:8080"));
  host.unreachable.delete(saved.id);
  await settled(() => button(view.root, "Test").click());
  await until(() => view.root.textContent!.includes("Reachable"));
});

test("a new session on another provider takes a model by name, and one whose server is down is refused with the reason", async (t) => {
  const { host, app, p, done } = await fakeDesk();
  t.after(done);
  host.providers = [{ id: "loc", name: "Local", kind: "custom", baseUrl: "http://127.0.0.1:8080", model: "qwen3-coder" }];
  app.store.set({ projects: host.projects, projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  await until(() => [...view.root.querySelectorAll("label")].some((l) => l.textContent === "Provider"));
  assert.equal(field(view.root, "Model").tagName, "SELECT", "Claude's models on Anthropic");
  await type(field<HTMLSelectElement>(view.root, "Provider"), "loc");
  assert.equal(field(view.root, "Model").tagName, "INPUT", "a model id typed for another provider");
  await settled(() => button(view.root, "List the server's models").click());
  await until(() => !!view.root.querySelector("datalist option[value='glm-4.7-flash']"));
  await type(field(view.root, "Model"), "glm-4.7-flash");

  host.unreachable.add("loc");
  await settled(() => button(view.root, "Start session").click());
  await until(() => view.root.textContent!.includes("Local is not reachable"));
  assert.equal(host.sessions.length, 0);
  host.unreachable.delete("loc");
  await settled(() => button(view.root, "Start session").click());
  await until(() => host.sessions.length === 1);
  const start = host.calls.filter((c) => c.method === "sessions.start").at(-1)!.params;
  assert.equal(start.provider, "loc");
  assert.equal(start.model, "glm-4.7-flash");
});

test("a session on another provider is marked with its name in the list, and one on Anthropic is not", async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  host.providers = [{ id: "loc", name: "Local", kind: "custom", baseUrl: "http://127.0.0.1:8080", model: "qwen3-coder" }];
  host.addSession(p.id, "On Claude", { provider: "anthropic" });
  host.addSession(p.id, "On local", { provider: "loc" });
  const client = createClient(host.connect);
  const app = deskController(client, memoryStorage());
  t.after(() => (app.dispose(), client.close()));
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => view.root.querySelector(".provider-badge")?.textContent === "Local");
  assert.deepEqual([...view.root.querySelectorAll(".session-row .list-title")].map((r) => r.textContent), ["On Claude", "On localLocal"]);
});

test("a host from before providers offers none, and says to update it", async (t) => {
  const host = new FakeHost();
  host.minor = 1;
  host.addProject("orchard", "/o");
  const client = createClient(host.connect);
  const app = deskController(client);
  t.after(() => (app.dispose(), client.close()));
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(ProviderSettings, null)));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Update Flockdeck on"));
  assert.ok(!host.calls.some((c) => c.method === "providers.list"));
});
