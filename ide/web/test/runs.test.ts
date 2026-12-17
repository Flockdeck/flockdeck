// Run configurations: running one in a shell of the dock, running the last one
// again, and never typing a command that changed since it was seen.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { actionFor } from "../src/app/shortcuts.ts";
import { abilities, RunsTab } from "../src/runs/RunsTab.tsx";
import { isGoMain, makeOffers, scriptOffers } from "../src/runs/scripts.ts";
import { fakeDesk, settle } from "./fakedesk.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { button, isOff, mount, settled, until } from "./dom.ts";
import { deskController } from "./deskapp.ts";

const dialog = (root: HTMLElement) => root.querySelector<HTMLElement>('[role="dialog"]')!;
/** The field labelled label in root. */
const field = (root: HTMLElement, label: string) => {
  const l = [...root.querySelectorAll("label")].find((x) => x.textContent === label)!;
  return root.ownerDocument.getElementById(l.htmlFor) as HTMLInputElement;
};
const typeIn = (el: HTMLInputElement, value: string) => {
  el.value = value;
  el.dispatchEvent(new Event("input", { bubbles: true }));
};

const starts = (host: { calls: { method: string; params: any }[] }) => host.calls.filter((c) => c.method === "runs.start").map((c) => c.params);

test("a configuration runs in a new shell of the dock, and running it again replaces that shell", async (t) => {
  const { host, p, app, done } = await fakeDesk();
  t.after(done);
  await app.desk.runs.save({ id: "", name: "Tests", command: "go test ./...", folder: "app" });
  const [run] = app.state.runs;
  assert.equal(run?.name, "Tests");

  await app.desk.runs.start(run!);
  const first = app.state.dockActive!;
  assert.deepEqual(app.state.dockTerms.map((x) => x.title), ["Tests"]);
  assert.ok(app.paneShown("terminal"));
  assert.deepEqual(app.state.lastRun, { projectId: p.id, id: run!.id, command: "go test ./...", termId: first });

  // The key is the dock's, so it works with the shell focused.
  assert.deepEqual(actionFor({ code: "F10", key: "F10", altKey: true, ctrlKey: false, metaKey: false, shiftKey: false }, "terminal", false), { type: "rerun" });
  await app.desk.runs.rerun();
  assert.equal(starts(host).at(-1).replace, first);
  assert.equal(starts(host).at(-1).command, "go test ./...");
  assert.deepEqual(app.state.dockTerms.map((x) => x.id), [app.state.dockActive]);
  assert.notEqual(app.state.dockActive, first);
});

test("a configuration changed since it last ran is shown, not run again", async (t) => {
  const { host, p, app, done } = await fakeDesk();
  t.after(done);
  await app.desk.runs.save({ id: "", name: "Serve", command: "npm start" });
  await app.desk.runs.start(app.state.runs[0]!);
  // Another window changes the command; this one hears of it.
  await app.transport.call("runs.save", { projectId: p.id, run: { ...app.state.runs[0]!, command: "npm run danger" } });
  await until(() => app.state.runs[0]?.command === "npm run danger");

  await app.desk.runs.rerun();
  assert.equal(starts(host).length, 1);
  assert.match(app.state.toast!.text, /Serve has changed since it last ran/);
  assert.equal(app.activeTab()?.kind, "runs");
});

test("a run of a command the host no longer has is refused, and the list is read again", async (t) => {
  const { host, p, app, done } = await fakeDesk();
  t.after(done);
  await app.desk.runs.save({ id: "", name: "Build", command: "make" });
  const shown = app.state.runs[0]!;
  // Changed behind the window's back, with no event.
  host.runs.set(p.id, [{ ...shown, command: "make clean" }]);
  await app.desk.runs.start(shown);
  assert.equal(app.state.dockTerms.length, 0);
  assert.match(app.state.toast!.text, /changed since it was shown/);
  assert.equal(app.state.runs[0]!.command, "make clean");
});

test("the tab lists the configurations and runs one", async (t) => {
  const { host, app, done } = await fakeDesk();
  t.after(done);
  await app.desk.runs.save({ id: "", name: "Lint", command: "golangci-lint run" });
  const view = await mount(h(App.Provider, { value: app }, h(RunsTab, {})));
  t.after(() => view.unmount());
  assert.match(view.root.textContent!, /Lint.*golangci-lint run.*top/);
  // Each row's buttons say whose they are.
  assert.equal(button(view.root, "Run").getAttribute("aria-label"), "Run Lint");
  assert.equal(button(view.root, "Edit").getAttribute("aria-label"), "Edit Lint");
  await settled(() => button(view.root, "Run").click());
  await settle();
  assert.equal(starts(host).length, 1);
  assert.match(view.root.textContent!, /Lint \(last run\)/);
});

test("a configuration's env file and variables are edited in its dialog and shown in the list", async (t) => {
  const { host, p, app, done } = await fakeDesk();
  t.after(done);
  await app.desk.runs.save({ id: "", name: "Serve", command: "go run ." });
  const view = await mount(h(App.Provider, { value: app }, [h(RunsTab, {}), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Edit").click());
  const d = dialog(view.root);
  // What the command can do besides run is said as it is typed.
  assert.match(d.textContent!, /It can be debugged\. Only a go test, node --test, vitest or pytest command runs in the test runner\./);
  assert.ok(field(d, "Folder to run in, from the top of the project"));
  await settled(() => typeIn(field(d, "Env file in this folder"), ".env"));
  await settled(() => typeIn(field(d, "Environment variables, one NAME=value a line"), "PORT=8080\nnot a line"));
  assert.ok(d.textContent!.includes("Line 2 is not NAME=value"));
  assert.ok(isOff(button(d, "Save")));
  await settled(() => typeIn(field(d, "Environment variables, one NAME=value a line"), "PORT=8080\nMODE=dev=1"));
  await settled(() => button(d, "Save").click());
  await until(() => host.runs.get(p.id)![0]!.envFile === ".env");
  assert.deepEqual(host.runs.get(p.id)![0]!.env, [{ name: "PORT", value: "8080" }, { name: "MODE", value: "dev=1" }]);
  await until(() => view.root.textContent!.includes("env file .env, 2 variables"));
});

test("an edited configuration can be saved as a new one, leaving the one edited as it was", async (t) => {
  const { host, p, app, done } = await fakeDesk();
  t.after(done);
  await app.desk.runs.save({ id: "", name: "Serve", command: "go run .", env: [{ name: "PORT", value: "8080" }] });
  const view = await mount(h(App.Provider, { value: app }, [h(RunsTab, {}), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Edit").click());
  const d = dialog(view.root);
  await settled(() => typeIn(field(d, "Command"), "go run . -verbose"));
  await settled(() => button(d, "Save as new").click());
  await until(() => host.runs.get(p.id)!.length === 2);
  const [old, made] = host.runs.get(p.id)!;
  assert.deepEqual([old!.name, old!.command], ["Serve", "go run ."]);
  // Not renamed, it is named a copy; its variables come with it.
  assert.deepEqual([made!.name, made!.command, made!.env], ["Serve copy", "go run . -verbose", [{ name: "PORT", value: "8080" }]]);
  assert.notEqual(made!.id, old!.id);
});

test("a watching device sees the names, and neither the commands nor a way to run them", async (t) => {
  const { host, p, t: transport, done } = await fakeDesk();
  t.after(done);
  host.runs.set(p.id, [{ id: "r1", name: "Deploy", command: "TOKEN=secret ./deploy", env: [{ name: "KEY", value: "hidden-value" }] }]);
  host.role = "watch";
  transport.close();
  const { createClient } = await import("../src/net/client.ts");
  const app = deskController(createClient(host.connect));
  t.after(() => app.dispose());
  await until(() => app.state.runs.length === 1);
  const view = await mount(h(App.Provider, { value: app }, h(RunsTab, {})));
  t.after(() => view.unmount());
  assert.doesNotMatch(view.root.textContent!, /secret|hidden-value|variable/);
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "Run"), "a watching device is offered Run");
});

test("configurations the host could not read are said once, with where the file is kept", async (t) => {
  const { host, app, done } = await fakeDesk();
  t.after(done);
  host.runsUnreadable = "/home/me/.config/flockdeck-ide/runs.json.damaged-20261210-150405.000";
  await app.desk.runs.load(app.state.projectId!);
  const view = await mount(h(App.Provider, { value: app }, h(RunsTab, {})));
  t.after(() => view.unmount());
  assert.match(view.root.textContent!, /could not be read.*runs\.json\.damaged-20261210/);
  await settled(() => button(view.root, "OK").click());
  await settle();
  assert.ok(host.calls.some((c) => c.method === "runs.told"));
  assert.doesNotMatch(view.root.textContent!, /could not be read/);
  await app.desk.runs.load(app.state.projectId!);
  await settled();
  assert.doesNotMatch(view.root.textContent!, /could not be read/, "said again");
});

test("package.json scripts are offered as configurations, each added only when asked", async (t) => {
  const { FakeHost } = await import("../src/net/fake.ts");
  const { createClient } = await import("../src/net/client.ts");
  const host = new FakeHost();
  const scripts = { test: "vitest run", unit: "node --test", build: "tsc -p .", lint: "eslint . && prettier --check .", postinstall: "husky", "bad;name": "x" };
  host.addProject("orchard", "/o", { "package.json": JSON.stringify({ name: "orchard", scripts }), "pnpm-lock.yaml": "" });
  const app = deskController(createClient(host.connect));
  t.after(() => app.dispose());
  await settle();
  const view = await mount(h(App.Provider, { value: app }, h(RunsTab, {})));
  t.after(() => view.unmount());
  const rows = () => [...view.root.querySelectorAll("tbody tr")].map((r) => [...r.querySelectorAll("td")].slice(0, 3).map((d) => d.textContent));
  await until(() => rows().length === 4);
  assert.deepEqual(rows(), [
    ["test", "vitest run", "npx vitest run"],
    ["unit", "node --test", "node --test"],
    ["build", "tsc -p .", "pnpm run build"],
    ["lint", "eslint . && prettier --check .", "pnpm run lint"],
  ]);
  // Nothing is run or kept until Add.
  assert.equal(host.calls.some((c) => c.method === "runs.save" || c.method === "runs.start"), false);
  await settled(() => view.root.querySelector<HTMLButtonElement>('[aria-label="Add test"]')!.click());
  await until(() => app.state.runs.length === 1 && rows().filter((r) => r[0] === "test").length === 1);
  assert.deepEqual(app.state.runs.map((r) => [r.name, r.command]), [["test", "npx vitest run"]]);
  // Added, the script is a configuration the test runner takes, and no longer offered.
  assert.match(rows()[0]![1]!, /npx vitest run/);
  assert.equal(view.root.querySelectorAll('[aria-label="Add test"]').length, 0);
  assert.ok([...view.root.querySelectorAll("[role=status]")].some((s) => s.textContent === "Added test."), "the addition was not said");
});

test("Makefile targets and Go programs are offered too, each under its own heading", async (t) => {
  const { FakeHost } = await import("../src/net/fake.ts");
  const { createClient } = await import("../src/net/client.ts");
  const host = new FakeHost();
  host.addProject("orchard", "/o", {
    Makefile: ".PHONY: build test\nbuild:\n\tgo build ./...\ntest: build\n\tgo test ./...\n%.o: %.c\n\tcc $<\nVERSION := 1\n",
    "cmd/server/main.go": "package main\n\nfunc main() {}\n",
    "tools/main.go": "package tools\n",
    "vendor/x/main.go": "package main\n\nfunc main() {}\n",
  });
  const app = deskController(createClient(host.connect));
  t.after(() => app.dispose());
  await settle();
  const view = await mount(h(App.Provider, { value: app }, h(RunsTab, {})));
  t.after(() => view.unmount());
  const rows = (title: string) => [...view.root.querySelectorAll(`section[aria-label="${title}"] tbody tr`)].map((r) => [...r.querySelectorAll("td")].slice(0, 3).map((d) => d.textContent));
  await until(() => rows("Go programs").length === 1);
  assert.deepEqual(rows("From the Makefile"), [
    ["build", "go build ./...", "make build"],
    ["test", "go test ./...", "make test"],
  ]);
  assert.deepEqual(rows("Go programs"), [["server", "cmd/server/main.go", "go run ."]]);
  await settled(() => view.root.querySelector<HTMLButtonElement>('[aria-label="Add server"]')!.click());
  await until(() => app.state.runs.length === 1);
  assert.deepEqual(app.state.runs.map((r) => [r.name, r.command, r.folder]), [["server", "go run .", "cmd/server"]]);
  await until(() => rows("Go programs").length === 0);
});

test("a Makefile offers the targets a person types, and a Go file is a program's only with package main and func main", () => {
  const names = (text: string) => makeOffers(text, []).map((o) => o.script);
  assert.deepEqual(names("all: a b\n\techo\n.DEFAULT_GOAL := all\nX ::= 1\ndist/app: main.go\nlint :\n\tx\nall:\n"), ["all", "lint"]);
  assert.deepEqual(makeOffers("run:\n\tgo run .\n", [{ id: "r", name: "run", command: "make run" }]), []);
  assert.ok(isGoMain("// x\npackage main\n\nfunc main() {\n}\n"));
  assert.ok(!isGoMain("package main\n\nfunc mainly() {}\n"));
  assert.ok(!isGoMain("package mainframe\nfunc main() {}\n"));
});

test("a script npm runs with its pre and post scripts is shown with them", () => {
  const scripts = { build: "tsc", prebuild: "rm -rf dist", postbuild: "node scripts/upload.js", unit: "node --test", preunit: "x" };
  const offers = (manager: string) => Object.fromEntries(scriptOffers(JSON.stringify({ scripts }), manager, []).map((o) => [o.script, o.around.map((a) => `${a.script}: ${a.body}`)]));
  assert.deepEqual(offers("npm").build, ["prebuild: rm -rf dist", "postbuild: node scripts/upload.js"]);
  // pnpm does not run them, and a test command runs alone, not through the manager.
  assert.deepEqual(offers("pnpm").build, []);
  assert.deepEqual(offers("npm").unit, []);
});

test("the dialog says whether a command can run as tests and be debugged", () => {
  assert.equal(abilities({ command: "go test ./..." }), "It can also run in the test runner, and be debugged.");
  assert.match(abilities({ command: "go run ." }), /^It can be debugged\. Only a go test/);
  assert.match(abilities({ command: "pytest" }), /^It can also run in the test runner\. Only go run, go test or a node/);
  assert.match(abilities({ command: "make build" }), /^It runs in a terminal\. Only a go test.+ Only go run, go test or a node/);
});

test("a run or a shell whose process ends says so once with its next step, Rerun or New shell, and takes it", { timeout: 30000 }, async (t) => {
  const { host, app, done } = await fakeDesk();
  t.after(done);
  const { Dock } = await import("../src/term/TerminalView.tsx");
  const { Announcer } = await import("../src/app/announce.tsx");
  const view = await mount(h(App.Provider, { value: app }, [h(Announcer, {}), h(Dock, null)]));
  t.after(() => view.unmount());
  const said = () => [...view.root.querySelectorAll("[role=status]")].map((r) => r.textContent).join("|");
  const bar = () => view.root.querySelector(".term-ended");

  await app.desk.runs.save({ id: "", name: "Tests", command: "go test ./..." });
  await app.desk.runs.start(app.state.runs[0]!);
  const first = app.state.dockActive!;
  await until(() => view.root.querySelector(".xterm") !== null);
  host.exit(first);
  await until(() => !!bar());
  assert.equal(bar()!.textContent, "The process has ended. Rerun");
  await until(() => said().includes("Tests has ended. Rerun runs it again."));
  assert.equal(said().split("has ended").length, 2, "said once");
  await settled(() => button(view.root, "Rerun").click());
  await until(() => starts(host).length === 2);
  assert.equal(starts(host).at(-1).replace, first, "in place of the shell that ended");
  assert.ok(!app.desk.runs.ranIn(first), "the shell it replaced is forgotten");
  assert.ok(app.desk.runs.ranIn(app.state.dockActive!));

  await app.openShell();
  const shell = app.state.dockActive!;
  await until(() => view.root.querySelector(`[data-terminal="${shell}"] .xterm`) !== null);
  host.exit(shell);
  await until(() => bar()?.textContent === "The process has ended. New shell");
  const shells = app.state.dockTerms.length;
  await settled(() => [...bar()!.querySelectorAll("button")].find((b) => b.textContent === "New shell")!.click());
  await until(() => app.state.dockTerms.length === shells + 1);
});

test("a device that only watches, and a terminal outside the dock, are offered no next step, and the end is said plainly", async (t) => {
  const { FakeHost } = await import("../src/net/fake.ts");
  const { createClient } = await import("../src/net/client.ts");
  const { memoryStorage } = await import("../src/app/storage.ts");
  const { Dock } = await import("../src/term/TerminalView.tsx");
  const { endedText } = await import("../src/term/Ended.tsx");
  for (const role of ["owner", "watch"] as const) {
    const host = new FakeHost();
    host.role = role;
    const app = deskController(createClient(host.connect), memoryStorage());
    t.after(() => app.dispose());
    await until(() => app.state.conn.status === "connected");
    app.store.set({ dockTerms: [{ id: "sh1", title: "zsh", cols: 80, rows: 8 }], dockActive: undefined });
    const view = await mount(h(App.Provider, { value: app }, h(Dock, null)));
    t.after(() => view.unmount());
    await settled();
    assert.equal(app.nextStep("sh1")?.label, role === "owner" ? "New shell" : undefined, role);
    assert.equal(app.nextStep("session-term"), undefined, "a terminal not in the dock, such as a session's, has none");
    assert.equal(endedText("zsh", app.nextStep("sh1")), role === "owner" ? "zsh has ended. New shell opens another." : "zsh has ended.");
  }
});
