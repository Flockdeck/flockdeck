import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { NewSession } from "../src/sessions/new/NewSession.tsx";
import { SessionsTool } from "../src/sessions/Sessions.tsx";
import { memoryStorage } from "../src/app/storage.ts";
import { ProviderSettings } from "../src/providers/ProviderSettings.tsx";
import { useProviders } from "../src/providers/state.ts";
import { effectiveProvider, providerName } from "../src/providers/model.ts";
import { leftText, needsDownload, parseEnv, statusText } from "../src/providers/setup.ts";
import { claudeBlocker } from "../src/claude/blocker.ts";
import { fakeDesk } from "./fakedesk.ts";
import { deskController } from "./deskapp.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { button, isOff, mount, settled, until } from "./dom.ts";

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

test("a provider's variables are Claude's own or the few allowed, once each, with no secret or address among them", () => {
  assert.deepEqual(parseEnv("MAX_THINKING_TOKENS=0\n\n API_TIMEOUT_MS = 60000 \nCLAUDE_CODE_MAX_OUTPUT_TOKENS=8000"), {
    env: [
      { name: "MAX_THINKING_TOKENS", value: "0" },
      { name: "API_TIMEOUT_MS", value: "60000" },
      { name: "CLAUDE_CODE_MAX_OUTPUT_TOKENS", value: "8000" },
    ],
  });
  for (const bad of ["PATH=/tmp", "ANTHROPIC_API_KEY=k", "ANTHROPIC_CUSTOM_HEADERS=x-api-key: k", "DISABLE_TELEMETRY", "API_TIMEOUT_MS=1\nAPI_TIMEOUT_MS=2", "ANTHROPIC_BASE_URL=https://elsewhere.test", "CLAUDE_CODE_USE_BEDROCK=1"]) assert.ok("error" in parseEnv(bad), bad);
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
  // A screen reader hears it: the result is in a live region, there before it.
  const result = [...view.root.querySelectorAll("tbody [role=status]")].find((r) => r.textContent === "Reachable");
  assert.ok(result, "the result is not in a status region");
});

test("an edit that sends a provider to another server says the kept token goes, and the host drops it", async (t) => {
  const { host, app, done } = await fakeDesk();
  t.after(done);
  host.providers = [{ id: "svc", name: "Service", kind: "custom", baseUrl: "https://example.test", model: "qwen", hasToken: true }];
  host.providerTokens.set("svc", "sk-kept");
  await app.readProviders();
  const view = await mount(h(App.Provider, { value: app }, h(ProviderSettings, null)));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("tbody tr"));
  await settled(() => button(view.root, "Edit").click());
  await until(() => document.body.textContent!.includes("A token is kept"));
  const dialog = document.body;
  await type(field(dialog, "Address"), "https://example.test/api");
  assert.ok(dialog.textContent!.includes("A token is kept"), "a path on the same server keeps it");
  await type(field(dialog, "Address"), "https://elsewhere.test");
  assert.ok(dialog.textContent!.includes("so the kept token is removed"));
  assert.ok(!dialog.textContent!.includes("Remove the kept token"));
  await settled(() => button(dialog, "Save").click());
  await until(() => host.providers[0]!.baseUrl === "https://elsewhere.test");
  assert.equal(host.providerTokens.has("svc"), false);
});

test("a new session on another provider takes a model by name, and one whose server is down is refused with the reason", async (t) => {
  const { host, app, p, done } = await fakeDesk();
  t.after(done);
  host.providers = [{ id: "loc", name: "Local", kind: "custom", baseUrl: "http://127.0.0.1:8080", model: "qwen3-coder" }];
  // The window read the list as it connected; it reads the one set here.
  await app.readProviders();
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

test("a local provider's status says what its server is doing, with how far a download has got", () => {
  assert.equal(statusText(undefined), "", "a service has no server of Flockdeck's");
  assert.equal(statusText({ id: "loc" }), "");
  assert.equal(statusText({ id: "loc", state: "downloading", completed: 1 * 2 ** 30, total: 4 * 2 ** 30 }), "Downloading the model: 1.0 GB of 4.0 GB");
  assert.equal(statusText({ id: "loc", state: "ready", vram: 18 * 2 ** 30 }), "Ready, using 18.0 GB of GPU memory");
  assert.equal(statusText({ id: "loc", state: "refused", reason: "Ollama is not installed" }), "Not running: Ollama is not installed");
});

test("a local model is downloaded only on a click, and the page follows the download and the load", async (t) => {
  const { host, app, done } = await fakeDesk();
  t.after(done);
  host.providers = [{ id: "loc", name: "Local", kind: "ollama", model: "qwen3:30b", port: 11435 }];
  // The window read the list as it connected; it reads the one set here.
  await app.readProviders();
  host.providerStates.set("loc", { id: "loc", state: "refused", code: "model_missing", reason: "the model is not downloaded: qwen3:30b" });
  const view = await mount(h(App.Provider, { value: app }, h(ProviderSettings, null)));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Not running: the model is not downloaded"));
  assert.ok(!host.calls.some((c) => c.method === "providers.pull"), "nothing is downloaded unasked");

  await settled(() => button(view.root, "Download model").click());
  await until(() => host.calls.some((c) => c.method === "providers.pull" && c.params.id === "loc"));
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Downloading..."));
  await settled(() => host.setProviderStatus({ id: "loc", state: "downloading", completed: 2 * 2 ** 30, total: 8 * 2 ** 30 }));
  await until(() => view.root.textContent!.includes("Downloading the model: 2.0 GB of 8.0 GB"));
  // A screen reader hears that it downloads, not every percent of it.
  const region = view.root.querySelector(".provider-status [role=status]")!;
  assert.equal(region.textContent, "Downloading the model");
  await settled(() => host.setProviderStatus({ id: "loc", state: "downloading", completed: 3 * 2 ** 30, total: 8 * 2 ** 30 }));
  await until(() => view.root.textContent!.includes("3.0 GB of 8.0 GB"));
  assert.ok(view.root.querySelector(".provider-status [role=status]") === region);
  assert.equal(region.textContent, "Downloading the model");
  // A download that fails leaves Download model the next step, as before it.
  await settled(() => host.setProviderStatus({ id: "loc", state: "refused", code: "pull_failed", reason: "The download of qwen3:30b failed: disk full." }));
  await until(() => button(view.root, "Download model").classList.contains("btn-primary"));
  await settled(() => host.setProviderStatus({ id: "loc", state: "ready", vram: 18 * 2 ** 30, warning: "The Ollama app has llama3 loaded as well." }));
  await until(() => view.root.textContent!.includes("Ready, using 18.0 GB of GPU memory"));
  assert.ok(view.root.textContent!.includes("The Ollama app has llama3 loaded as well."));
});

test("a provider a project names is not removed, and the refusal names the project", async (t) => {
  const { host, app, p, done } = await fakeDesk();
  t.after(done);
  host.providers = [{ id: "loc", name: "Local", kind: "custom", baseUrl: "http://127.0.0.1:8080", model: "qwen3-coder" }];
  // The window read the list as it connected; it reads the one set here.
  await app.readProviders();
  host.projects.find((x) => x.id === p.id)!.provider = "loc";
  const view = await mount(h(App.Provider, { value: app }, h(ProviderSettings, null)));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("http://127.0.0.1:8080"));
  await settled(() => button(view.root, "Remove...").click());
  const dialog = app.state.dialog;
  assert.ok(dialog?.kind === "confirm");
  await assert.rejects(dialog.run(), /Local is used by the project orchard\. Choose another provider for it first\./);
  assert.equal(host.providers.length, 1);
});

test("a signed-out Claude Code blocks only sessions on Anthropic", async (t) => {
  const out = { installed: true, version: "2.1.300", signedIn: false };
  assert.equal(claudeBlocker({ ...out, provider: "Local" }, "box"), undefined, "the project runs on Local");
  assert.equal(claudeBlocker({ ...out, provider: "Local" }, "box", true, "")?.kind, "signin", "this session is on Anthropic");
  assert.equal(claudeBlocker(out, "box", true, "Local"), undefined, "this session is on Local");
  assert.equal(claudeBlocker({ installed: false, provider: "Local" }, "box")?.kind, "install", "every provider runs Claude Code");

  const { host, app, p, done } = await fakeDesk();
  t.after(done);
  host.signedIn = false;
  host.providers = [{ id: "loc", name: "Local", kind: "custom", baseUrl: "http://127.0.0.1:8080", model: "qwen3-coder" }];
  // The window read the list as it connected; it reads the one set here.
  await app.readProviders();
  host.projects.find((x) => x.id === p.id)!.provider = "loc";
  app.store.set({ projects: host.projects, projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  await until(() => [...view.root.querySelectorAll("label")].some((l) => l.textContent === "Provider"));
  await until(() => host.calls.some((c) => c.method === "claude.status"));
  await settled();
  assert.ok(!view.root.textContent!.includes("isn't signed in"), "no sign-in asked for the project's provider");
  await type(field<HTMLSelectElement>(view.root, "Provider"), "anthropic");
  await until(() => view.root.textContent!.includes("Claude Code isn't signed in"));
});

test("every view shows the one provider list, read once, and a change made in another window reaches them all", async (t) => {
  const { host, app, done } = await fakeDesk();
  t.after(done);
  const Names = () => h("p", { class: "names" }, useProviders().map((x) => x.name).join(", "));
  const view = await mount(h(App.Provider, { value: app }, h("div", null, h(Names, null), h(Names, null), h(ProviderSettings, null))));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("tbody tr"));
  await settled();
  assert.equal(host.calls.filter((c) => c.method === "providers.list").length, 1, "one read for every view");

  // Another window adds one: the host tells this window, which reads nothing.
  host.providers = [{ id: "loc", name: "Local", kind: "custom", baseUrl: "http://127.0.0.1:8080", model: "qwen3-coder" }];
  await settled(() => host.emit("providers.changed", host.providerList()));
  await until(() => [...view.root.querySelectorAll(".names")].every((n) => n.textContent === "Anthropic, Local"));
  await until(() => view.root.textContent!.includes("http://127.0.0.1:8080"));
  assert.equal(host.calls.filter((c) => c.method === "providers.list").length, 1);
});

test("the Ollama form says the model is a name from Ollama's library to download once saved, and what context and its cache cost", async (t) => {
  const { app, done } = await fakeDesk();
  t.after(done);
  const view = await mount(h(App.Provider, { value: app }, h(ProviderSettings, null)));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("tbody tr"));
  await type(field<HTMLSelectElement>(view.root, "Add"), "ollama");
  await settled(() => button(view.root, "Add provider...").click());
  await until(() => !!document.querySelector("dialog, .dialog"));
  const hintOf = (label: string) => document.getElementById(field(document.body, label).getAttribute("aria-describedby")!.split(" ")[0]!)?.textContent;
  assert.equal(hintOf("Model"), "A name from ollama.com/library with its size, such as qwen3-coder:30b. Save, then Download model.");
  assert.equal(hintOf("Context length"), "Tokens. Claude Code needs about 64k. A longer context takes more GPU memory.");
  assert.equal(hintOf("KV cache type"), "How the context is kept in GPU memory. q8_0 takes half the memory of f16, q4_0 a quarter, and answers a little less well.");
  // Running sessions keep what they started with, and the server its settings until they end.
  assert.ok(
    document.body.textContent!.includes(
      "Sessions started after you save use these settings; running ones keep theirs until they restart. Flockdeck's Ollama server starts again with its new settings once none of its sessions are running.",
    ),
  );
});

test("a download under way can be paused, which says what came down is kept and leaves Download model the next step", async (t) => {
  const { host, app, done } = await fakeDesk();
  t.after(done);
  host.providers = [{ id: "loc", name: "Local", kind: "ollama", model: "qwen3:30b", port: 11435 }];
  await app.readProviders();
  host.providerStates.set("loc", { id: "loc", state: "refused", code: "model_missing", reason: "the model is not downloaded: qwen3:30b" });
  const view = await mount(h(App.Provider, { value: app }, h(ProviderSettings, null)));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Not running"));
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "Pause download"), "nothing to pause yet");
  await settled(() => button(view.root, "Download model").click());
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Pause download"));
  await settled(() => button(view.root, "Pause download").click());
  await until(() => host.calls.some((c) => c.method === "providers.cancelPull" && c.params.id === "loc"));
  await until(() => view.root.textContent!.includes("The download of qwen3:30b is paused. What came down is kept, so Download model goes on from there."));
  await until(() => button(view.root, "Download model").classList.contains("btn-primary"));
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "Pause download"));
});

test("a download says about how long it has left, at the speed it has gone since it was first seen", () => {
  const start = { at: 0, done: 1 * 2 ** 30 };
  const gb = (n: number) => n * 2 ** 30;
  assert.equal(leftText(start, gb(2), gb(19), 5_000), "", "not before ten seconds");
  assert.equal(leftText(start, gb(1), gb(19), 60_000), "", "nor before it moves");
  // 1 GB a minute, 17 GB to go.
  assert.equal(leftText(start, gb(2), gb(19), 60_000), ", about 17 minutes left");
  assert.equal(leftText(start, gb(18.5), gb(19), 17.5 * 60_000), ", about a minute left");
  // 0.1 GB a minute, 17.9 GB to go.
  assert.equal(leftText(start, gb(1.1), gb(19), 60_000), ", about 3 hours left");
  assert.equal(statusText({ id: "loc", state: "downloading", completed: gb(2), total: gb(19) }), "Downloading the model: 2.0 GB of 19.0 GB");
});

test("the settings' status line adds the time a download has left once it has gone on a while", async (t) => {
  const { host, app, done } = await fakeDesk();
  t.after(done);
  // The clock runs on, so the waits below still time out, and jumps a minute when told.
  const real = Date.now.bind(Date);
  let skew = 0;
  t.mock.method(Date, "now", () => real() + skew);
  host.providers = [{ id: "loc", name: "Local", kind: "ollama", model: "qwen3:30b", port: 11435 }];
  await app.readProviders();
  host.providerStates.set("loc", { id: "loc", state: "downloading", completed: 2 ** 30, total: 19 * 2 ** 30 });
  const view = await mount(h(App.Provider, { value: app }, h(ProviderSettings, null)));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("1.0 GB of 19.0 GB"));
  assert.ok(!view.root.textContent!.includes("left"));
  skew += 60_000;
  await settled(() => host.setProviderStatus({ id: "loc", state: "downloading", completed: 2 * 2 ** 30, total: 19 * 2 ** 30 }));
  await until(() => view.root.textContent!.includes("2.0 GB of 19.0 GB, about 17 minutes left"));
});

test("Download model waits for Ollama to be installed, with where to get it beside it", async (t) => {
  const { host, app, done } = await fakeDesk();
  t.after(done);
  host.providers = [{ id: "loc", name: "Local", kind: "ollama", model: "qwen3:30b", port: 11435 }];
  await app.readProviders();
  host.providerStates.set("loc", { id: "loc", state: "refused", code: "not_installed", reason: "Ollama is not installed. Install it from ollama.com. Flockdeck looks for it again at the next Test or session, with no restart." });
  const view = await mount(h(App.Provider, { value: app }, h(ProviderSettings, null)));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Ollama is not installed"));
  const download = button(view.root, "Download model");
  assert.ok(isOff(download));
  assert.equal(document.getElementById(download.getAttribute("aria-describedby")!)!.textContent, "Install Ollama from ollama.com first");
  const link = view.root.querySelector<HTMLAnchorElement>(".provider-status a")!;
  assert.deepEqual([link.textContent, link.getAttribute("href")], ["ollama.com", "https://ollama.com"]);
  // Installed, its next status offers the download.
  await settled(() => host.setProviderStatus({ id: "loc", state: "refused", code: "model_missing", reason: "qwen3:30b is not downloaded" }));
  await until(() => !isOff(button(view.root, "Download model")));
  assert.ok(button(view.root, "Download model").classList.contains("btn-primary"));
});

test("mlx-asm is added from its preset with its files and settings, and a test starts it and says what it serves", async (t) => {
  const { host, app, done } = await fakeDesk();
  t.after(done);
  const view = await mount(h(App.Provider, { value: app }, h(ProviderSettings, null)));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("tbody tr"));
  await type(field<HTMLSelectElement>(view.root, "Add"), "mlxasm");
  await settled(() => button(view.root, "Add provider...").click());
  await until(() => !!document.querySelector("dialog, .dialog"));
  const dialog = document.body;
  // mlx-asm serves its one model on a port of Flockdeck's: no address, token or model to give.
  for (const none of ["Address", "Token", "Model"]) assert.throws(() => field(dialog, none), /no field/, none);
  const hintOf = (label: string) => document.getElementById(field(dialog, label).getAttribute("aria-describedby")!.split(" ")[0]!)?.textContent;
  assert.equal(hintOf("mlx-asm program"), "The full path of the mlx-asm you built from github.com/lintware/mlx-asm, in its checkout's build folder. Empty finds mlx-asm on PATH.");
  for (const none of ["Backend", "Threads"]) assert.throws(() => field(dialog, none), /no field/, `${none}: serving is always Metal`);
  assert.ok(isOff(button(dialog, "Save")), "a model file is needed");
  assert.throws(() => field(dialog, "Draft tokens"), /no field/, "no draft count without a draft model");
  await type(field(dialog, "mlx-asm program"), "/Users/me/mlx-asm/build/mlx-asm");
  await type(field(dialog, "Model file"), "/Users/me/models/Qwen4-35B-A3B-Q8_0-00001-of-00003.gguf");
  await type(field(dialog, "Draft model file"), "/Users/me/models/Qwen4-35B-A3B-Dflash2-Q8_0.gguf");
  await type(field(dialog, "Draft tokens"), "5");
  assert.ok(
    dialog.textContent!.includes("mlx-asm starts again with its new settings once none of its sessions are running.") && !dialog.textContent!.includes("The token is not shown again."),
    dialog.textContent!,
  );
  await settled(() => button(dialog, "Save").click());
  await until(() => host.providers.length === 1);
  const saved = host.providers[0]!;
  assert.equal(saved.kind, "mlxasm");
  assert.equal(saved.program, "/Users/me/mlx-asm/build/mlx-asm");
  assert.equal(saved.modelPath, "/Users/me/models/Qwen4-35B-A3B-Q8_0-00001-of-00003.gguf");
  assert.equal(saved.draftCount, 5);
  assert.equal(saved.port, 11436);
  await until(() => view.root.textContent!.includes("Local (mlx-asm), port 11436, Qwen4-35B-A3B-Q8_0-00001-of-00003.gguf"));

  host.providerModels = ["qwen4-35b-a3b"];
  await settled(() => button(view.root, "Test").click());
  await until(() => view.root.textContent!.includes("Ready, serving qwen4-35b-a3b"));
  // Nothing is downloaded for mlx-asm.
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "Download model"));
});

test("mlx-asm is offered where it cannot run, with why, and not added there", async (t) => {
  const { host, app, done } = await fakeDesk();
  t.after(done);
  host.mlxasmUnavailable = "mlx-asm serves models only on a Mac. Use it on a Mac, or add a Local (Ollama) provider.";
  await app.readProviders();
  const view = await mount(h(App.Provider, { value: app }, h(ProviderSettings, null)));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector("tbody tr"));
  await type(field<HTMLSelectElement>(view.root, "Add"), "mlxasm");
  assert.ok(view.root.textContent!.includes(host.mlxasmUnavailable), view.root.textContent!);
  assert.ok(isOff(button(view.root, "Add provider...")));
  await type(field<HTMLSelectElement>(view.root, "Add"), "ollama");
  assert.ok(!view.root.textContent!.includes(host.mlxasmUnavailable));
  assert.ok(!isOff(button(view.root, "Add provider...")));
});

test("mlx-asm's status says it loads its model as it starts, and a missing model file is not a download", () => {
  assert.equal(statusText({ id: "m", state: "starting" }, "mlxasm"), "Starting mlx-asm and loading the model...");
  assert.equal(statusText({ id: "o", state: "starting" }, "ollama"), "Starting Ollama...");
  assert.equal(statusText({ id: "m", state: "ready" }, "mlxasm"), "Ready");
  const missing = { id: "m", state: "refused", code: "model_missing", reason: "There is no model file at ~/m.gguf. Check the model's path in Settings > Providers." } as const;
  assert.equal(needsDownload(missing, "mlxasm"), false);
  assert.equal(needsDownload(missing, "ollama"), true);
});
