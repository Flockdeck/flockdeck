// The command box's search in files, with its toggles, and its symbol search,
// in a browser DOM.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { CommandBox, recentActions } from "../src/search/CommandBox.tsx";
import { hitMatch } from "../src/search/search.ts";
import { findQuery } from "../src/search/open.ts";
import { actionFor } from "../src/app/shortcuts.ts";
import { terminalKey, terminalKeys } from "../src/term/zoom.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { mount, settled, until, window } from "./dom.ts";

test("a hit marks the match the host found: at its column, or the first when the line was cut", () => {
  const q = { query: "ab", caseSensitive: false, regex: false, wholeWord: false };
  assert.deepEqual(hitMatch("ab xab AB", 5, q), [4, 6]);
  assert.deepEqual(hitMatch("ab xab AB", 99, q), [0, 2], "an excerpt of a long line starts elsewhere");
  assert.deepEqual(hitMatch("ab xab AB", 1, { ...q, caseSensitive: true, query: "AB" }), [7, 9]);
  assert.deepEqual(hitMatch("xab ab", 1, { ...q, wholeWord: true }), [4, 6]);
  assert.deepEqual(hitMatch("a.b axb", 1, { ...q, query: "a.b" }), [0, 3], "text is not a pattern");
  assert.deepEqual(hitMatch("f(x) f(y)", 6, { ...q, regex: true, query: "f\\(\\w\\)" }), [5, 9]);
  assert.equal(hitMatch("ab", 1, { ...q, regex: true, query: "(?P<n>ab)" }), undefined, "a pattern this browser cannot read marks nothing");
});

test("search in files by whole word and by pattern", { timeout: 30000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "run\nrunner\nf(x\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await settled(() => app.switchProject(p.id));
  app.store.set({ command: { chip: "Text in files" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  const root = view.root;
  const rows = () => [...root.querySelectorAll(".command-row")].map((r) => r.getAttribute("aria-label") ?? r.textContent ?? "");
  const type = (text: string) =>
    settled(() => {
      const input = root.querySelector<HTMLInputElement>("input[role=combobox]")!;
      input.value = text;
      input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
    });
  const toggle = (label: string) =>
    settled(() => {
      const box = [...root.querySelectorAll("label.check")].find((l) => l.textContent === label)!.querySelector("input")!;
      box.click();
    });

  // It says where it looks, and what it leaves out.
  assert.equal(root.querySelector(".command-scope")?.textContent, "In orchard. Files git ignores, binary files and links are not searched.");
  await type("run");
  await until(() => rows().length === 2);
  assert.deepEqual([...root.querySelectorAll(".command-match")].map((m) => m.textContent), ["run", "run"], "each row marks what matched");
  await toggle("Whole word");
  await until(() => rows().length === 1 && rows()[0]!.includes("a.ts line 1"));

  await toggle("Whole word");
  await type("f(");
  await until(() => rows().length === 1 && rows()[0]!.includes("a.ts line 3"));
  await toggle("Regex");
  await until(() => root.textContent!.includes("Search failed: The pattern is not valid"));
  await type("^r\\w+r$");
  await until(() => rows().length === 1 && rows()[0]!.includes("a.ts line 2"));

  // The file mask goes with the search, and the project keeps it.
  const mask = () => root.querySelector<HTMLInputElement>("input[aria-label='File mask']")!;
  // How to write one is read out with the field, not only shown on hover.
  assert.equal(root.querySelector(`#${mask().getAttribute("aria-describedby")}`)?.textContent, "Such as *.go, !vendor/. ! leaves files out.");
  await settled(() => {
    mask().value = "*.ts, !gen/";
    mask().dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await until(() => host.calls.findLast((c) => c.method === "files.search")?.params.mask === "*.ts, !gen/");
  view.unmount();
  const again = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => again.unmount());
  assert.equal(again.root.querySelector<HTMLInputElement>("input[aria-label='File mask']")!.value, "*.ts, !gen/");
});

test("Go to symbol searches the checkout's symbols and opens the file at the one picked", { timeout: 30000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.go": "type Server struct {\n\tStart()\n\tStop()\n}\n" });
  const at = (line: number, from: number, to: number) => ({ start: { line, character: from }, end: { line, character: to } });
  host.symbols.set("a.go", [
    { name: "Server", kind: "struct", range: at(0, 0, 20), selection: at(0, 5, 11), children: [{ name: "Stop", kind: "method", range: at(2, 1, 7), selection: at(2, 1, 5) }] },
  ]);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await settled(() => app.switchProject(p.id));
  app.store.set({ command: { chip: "Symbols" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  const input = view.root.querySelector<HTMLInputElement>("input[role=combobox]")!;
  assert.ok(document.activeElement === input);
  input.value = "stop";
  await settled(() => input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event));
  const rows = () => [...view.root.querySelectorAll(".command-row")].map((r) => r.textContent ?? "");
  await until(() => rows().length === 1);
  // The options are read one at a time; their count is said.
  assert.equal(view.root.querySelector(".command [role=status]")?.textContent, "1 result.");
  assert.match(rows()[0]!, /Server\.Stop/);
  assert.match(rows()[0]!, /a\.go:3/);
  await settled(() => input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true })));
  assert.deepEqual(app.activeTab(), { kind: "file", path: "a.go", checkout: "", line: 3, col: 2 });
});

test("Everything finds settings, and symbols once a server of the checkout runs", { timeout: 30000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.go": "func Inlay() {}\n" });
  const at = { start: { line: 0, character: 5 }, end: { line: 0, character: 10 } };
  host.symbols.set("a.go", [{ name: "Inlay", kind: "function", range: at, selection: at }]);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await settled(() => app.switchProject(p.id));
  app.store.set({ command: { chip: "Everything" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  const input = view.root.querySelector<HTMLInputElement>("input[role=combobox]")!;
  const rows = () => [...view.root.querySelectorAll(".command-row")].map((r) => r.textContent ?? "");
  input.value = "inlay";
  await settled(() => input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event));
  await until(() => rows().some((r) => r.includes("Inlay hints")));
  assert.ok(!rows().some((r) => r.includes("Symbol")), "symbols were asked for with no server running");
  await settled(() => app.desk.lsp.store.set({ servers: { go: { projectId: p.id, checkout: "", language: "go", state: "running", server: "fake" } } }));
  await until(() => rows().some((r) => r.includes("Symbol") && r.includes("a.go:1")));
  const setting = [...view.root.querySelectorAll<HTMLElement>(".command-row")].find((r) => r.textContent!.includes("Inlay hints"))!;
  await settled(() => setting.click());
  assert.equal(app.activeTab()?.kind, "settings");
  // And by the other words Settings' own search finds each by.
  for (const [typed, found] of [["theme", "Accent"], ["format on save", "Reformat files with the language server when they are saved"]]) {
    input.value = typed;
    await settled(() => input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event));
    await until(() => rows().some((r) => r.includes(found)));
  }
});

test("Ctrl+Shift+F searches the files for the selected text, when it is on one line", { timeout: 30000 }, async (t) => {
  assert.deepEqual(actionFor({ code: "KeyF", key: "F", altKey: false, ctrlKey: true, metaKey: false, shiftKey: true }, "editor", false), {
    type: "commandBox",
    chip: "Text in files",
  });
  assert.deepEqual(actionFor({ code: "KeyF", key: "f", altKey: false, ctrlKey: false, metaKey: true, shiftKey: true }, "other", true), {
    type: "commandBox",
    chip: "Text in files",
  });
  assert.equal(findQuery("needle"), "needle");
  assert.equal(findQuery("two\nlines"), undefined, "a selection of lines is not a search");
  assert.equal(findQuery(""), undefined);

  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "needle\nhay\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await settled(() => app.switchProject(p.id));
  app.store.set({ command: { chip: "Text in files", query: "needle" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  assert.equal(view.root.querySelector<HTMLInputElement>("input[role=combobox]")!.value, "needle");
  await until(() => [...view.root.querySelectorAll(".command-row")].some((r) => r.getAttribute("aria-label")?.includes("a.ts line 1")));
});

test("every action with a key is in the command box under its name, with its key, and so is the shortcut list", { timeout: 60000 }, async (t) => {
  const { shortcutList, bindingOf, comboLabel } = await import("../src/settings/model.ts");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "x\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await settled(() => app.switchProject(p.id));
  // Save and Select in Files are offered with a file on screen.
  await settled(() => app.openFile("a.ts", 1, 1));
  app.store.set({ command: { chip: "Actions" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  const root = view.root;
  const type = (text: string) =>
    settled(() => {
      const input = root.querySelector<HTMLInputElement>("input[role=combobox]")!;
      input.value = text;
      input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
    });
  const rows = () => [...root.querySelectorAll(".command-row")].map((r) => r.textContent ?? "");
  // Search is the box itself.
  for (const s of shortcutList.filter((x) => x.id !== "commandBox")) {
    await type(s.label);
    const key = comboLabel(bindingOf(s.id, {}), false);
    assert.ok(rows().some((r) => r.includes(s.label) && r.includes(key)), `${s.label} (${key}) in ${JSON.stringify(rows())}`);
  }
  await type("Keyboard shortcuts");
  assert.ok(rows().some((r) => r.includes("Keyboard shortcuts") && r.includes("F1")));
});

test("Help lists every key the window answers: the key table's, F1 and F6, and Go to line in the desktop app", async () => {
  const { shortcuts } = await import("../src/app/HelpDialog.tsx");
  const { shortcutList, bindingOf, comboLabel } = await import("../src/settings/model.ts");
  const { goToLineKey } = await import("../src/app/shortcuts.ts");
  for (const mac of [false, true]) {
    const keys = shortcuts({}, mac, true).map(([k]) => k);
    for (const s of shortcutList) assert.ok(keys.includes(comboLabel(bindingOf(s.id, {}, mac), mac)), `${s.label} on ${mac ? "a Mac" : "Windows"}`);
    // The keys actionFor answers outside the table.
    assert.equal(actionFor({ key: "F1", code: "F1", altKey: false, ctrlKey: false, metaKey: false, shiftKey: false }, "other", mac)?.type, "help");
    assert.ok(keys.includes("F1"));
    assert.ok(keys.includes("F6 / Shift+F6"));
    assert.ok(keys.includes(comboLabel(goToLineKey(mac), mac)), "Go to line, in the desktop app");
    assert.ok(!shortcuts({}, mac, false).some(([, v]) => v === "Go to line"), "a browser keeps that key");
    // A terminal's own keys, as terminalKey answers them.
    for (const [k] of terminalKeys(mac)) {
      assert.ok(keys.includes(k), k);
      for (const one of k.split(" / ")) {
        const e = { code: "Key" + one.slice(-1), ctrlKey: one.includes("Ctrl"), shiftKey: one.includes("Shift"), altKey: false, metaKey: one.includes("Cmd") };
        assert.ok(terminalKey(e, mac), `${one} is a terminal key`);
      }
    }
  }
});

test("an action is found by the other words people type for it", { timeout: 30000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o");
  const s = host.addSession(p.id, "Fix the form", { state: "idle" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions?.length);
  await settled(() => app.switchProject(p.id));
  await settled(() => app.openSession(s.id));
  app.store.set({ command: { chip: "Actions" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  const type = (text: string) =>
    settled(() => {
      const input = view.root.querySelector<HTMLInputElement>("input[role=combobox]")!;
      input.value = text;
      input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
    });
  const labels = () => [...view.root.querySelectorAll(".command-row .ellipsis")].map((r) => r.textContent ?? "");
  await type("kill");
  assert.ok(labels().includes("End session..."), JSON.stringify(labels()));
  await type("preferences");
  assert.equal(labels()[0], "Settings");
  // What someone new types for what they want first.
  for (const [typed, found] of [
    ["new terminal", "New shell"],
    ["open terminal", "New shell"],
    ["hotkeys", "Keyboard shortcuts"],
    ["keybindings", "Keyboard shortcuts"],
    ["new chat", "New session"],
    ["start claude", "New session"],
    ["file tree", "Files"],
    ["explorer", "Files"],
  ]) {
    await type(typed!);
    assert.ok(labels().slice(0, 3).includes(found!), `${typed}: ${JSON.stringify(labels().slice(0, 3))}`);
  }
});

test("the command box offers the session you were just in first, after any waiting, and the one on screen last", { timeout: 30000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "a" });
  const [a, b, c] = ["Alpha", "Bravo", "Charlie"].map((n) => host.addSession(p.id, n, { state: "idle" }));
  host.addSession(p.id, "Delta", { state: "waiting", waitingFor: "permission", tool: "Bash" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await settled(() => app.switchProject(p.id));
  await until(() => app.state.sessions?.length === 4);
  for (const s of [a!, c!, b!]) await settled(() => app.openSession(s.id));
  app.store.set({ command: { chip: "Everything" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  const names = () => [...view.root.querySelectorAll(".command-row")].map((r) => r.textContent ?? "").filter((x) => /Alpha|Bravo|Charlie|Delta/.test(x)).map((x) => x.match(/Alpha|Bravo|Charlie|Delta/)![0]);
  await until(() => names().length === 4);
  assert.deepEqual(names(), ["Delta", "Charlie", "Alpha", "Bravo"]);
});

test("Files finds a file on the host, and on an older host from every name", { timeout: 30000 }, async (t) => {
  for (const minor of [7, 6]) {
    const host = new FakeHost();
    host.minor = minor;
    const p = host.addProject("orchard", "/o", { "src/Controller.ts": "", "src/model.go": "" });
    const app = deskController(createClient(host.connect), memoryStorage());
    t.after(() => app.dispose());
    await settled();
    await settled(() => app.switchProject(p.id));
    app.store.set({ command: { chip: "Files" } });
    const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
    t.after(() => view.unmount());
    await settled(() => {
      const input = view.root.querySelector<HTMLInputElement>("input[role=combobox]")!;
      input.value = "ctrl";
      input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
    });
    const rows = () => [...view.root.querySelectorAll(".command-row")].map((r) => r.textContent ?? "");
    await until(() => rows().length === 1 && rows()[0]!.includes("Controller.ts"));
    const asked = host.calls.map((c) => c.method);
    assert.equal(asked.includes("files.find"), minor >= 7, `minor ${minor}: ${asked.join(", ")}`);
  }
});

/** The command box on Actions, with a way to type in it and read its rows. */
async function actionBox(t: { after: (f: () => unknown) => void }, prepare?: (host: FakeHost, projectId: string) => void) {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "x\n" });
  prepare?.(host, p.id);
  const storage = memoryStorage();
  const app = deskController(createClient(host.connect), storage);
  t.after(() => app.dispose());
  await settled();
  await settled(() => app.switchProject(p.id));
  await until(() => typeof app.state.status === "object");
  const open = async () => {
    app.store.set({ command: { chip: "Actions" } });
    const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
    t.after(() => view.unmount());
    return view.root;
  };
  let root = await open();
  const type = (text: string) =>
    settled(() => {
      const input = root.querySelector<HTMLInputElement>("input[role=combobox]")!;
      input.value = text;
      input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
    });
  const rows = () => [...root.querySelectorAll<HTMLElement>(".command-row")];
  const row = (label: string) => rows().find((r) => r.querySelector(".ellipsis")?.textContent === label);
  const reopen = async () => {
    root = await open();
  };
  return { app, host, type, rows, row, reopen };
}

test("Search has git's actions: commit is found by its name and the words for it, and opens Changes at the message", { timeout: 30000 }, async (t) => {
  const box = await actionBox(t, (host, id) => host.changes.set(id, [{ path: "a.ts", index: ".", worktree: "M", conflict: false }]));
  for (const word of ["commit", "save", "checkin"]) {
    await box.type(word);
    assert.ok(box.row("Commit..."), `${word}: ${JSON.stringify(box.rows().map((r) => r.textContent))}`);
  }
  await box.type("history");
  assert.ok(box.row("Git log"), "history");
  for (const label of ["Push...", "Pull", "Fetch", "Stash changes...", "Undo last commit...", "Branches...", "Git log", "Stashes", "Review changes"]) {
    await box.type(label);
    assert.ok(box.row(label), label);
  }
  await box.type("commit");
  assert.match(box.row("Commit...")!.textContent!, /Ctrl\+Enter in the message field/, "its key, where it is pressed");
  await settled(() => box.row("Commit...")!.click());
  assert.ok(box.app.paneShown("changes"));
});

test("an action that cannot run now is listed with why, and choosing it says so and runs nothing", { timeout: 30000 }, async (t) => {
  const box = await actionBox(t);
  await box.type("commit");
  const commit = box.row("Commit...")!;
  assert.equal(commit.getAttribute("aria-disabled"), "true");
  assert.match(commit.textContent!, /No changes to commit/);
  await settled(() => commit.click());
  assert.ok(!box.app.paneShown("changes"));
  assert.ok(box.app.state.command, "the search stays open");
  await box.type("stash");
  assert.match(box.row("Stash changes...")!.textContent!, /No changes to stash/);
});

test("actions chosen lately come first, the newest first, and are kept across windows", { timeout: 30000 }, async (t) => {
  const box = await actionBox(t);
  const labels = () => box.rows().map((r) => r.querySelector(".ellipsis")?.textContent);
  await box.type("");
  const before = labels();
  const [older, newer] = [before[5]!, before[9]!];
  for (const pick of [older, newer]) {
    await box.reopen();
    await box.type("");
    await settled(() => box.row(pick)!.click());
  }
  await box.reopen();
  await box.type("");
  assert.deepEqual(labels().slice(0, 2), [newer, older]);
  // Of two a query matches as well, the one chosen lately comes first.
  await box.type("settings: ");
  const git = labels();
  assert.ok(git.length > 2, JSON.stringify(git));
  await settled(() => box.row(git[1]!)!.click());
  await box.reopen();
  await box.type("settings: ");
  assert.deepEqual(labels().slice(0, 2), [git[1], git[0]]);
  assert.deepEqual(recentActions(box.app.storage).slice(0, 3), [git[1], newer, older]);
});

test("text in files lists each file once, with its match count, its matches under it, and the keys move through the matches across files", { timeout: 30000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "run\nx\nrun again\n", "b.ts": "and run\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await settled(() => app.switchProject(p.id));
  app.store.set({ command: { chip: "Text in files" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  const root = view.root;
  const input = root.querySelector<HTMLInputElement>("input[role=combobox]")!;
  await settled(() => {
    input.value = "run";
    input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event);
  });
  await until(() => root.querySelectorAll(".command-row").length === 3);
  const results = root.querySelector(".command-results")!;
  // Heads and rows in order: a head, then its matches, by line.
  const order = [...results.children].map((c) => (c.classList.contains("command-file") ? `# ${c.textContent}` : c.querySelector(".muted")!.textContent));
  assert.deepEqual(order, ["# a.ts2 matches", "Line 1", "Line 3", "# b.ts1 match", "Line 1"]);
  assert.ok([...root.querySelectorAll(".command-file")].every((f) => f.getAttribute("role") === "presentation"), "a head is not an option");
  const selected = () => root.querySelector(".command-row.is-selected")!.getAttribute("aria-label");
  assert.equal(selected(), "run, a.ts line 1");
  const key = (k: string) => settled(() => root.querySelector(".command")!.dispatchEvent(new window.KeyboardEvent("keydown", { key: k, bubbles: true }) as unknown as Event));
  await key("ArrowDown");
  await key("ArrowDown");
  assert.equal(selected(), "and run, b.ts line 1", "the next match after a file's last is the next file's first");
});

test("Search ranks a name the query's words start above letters merely in order, and leaves those out once there is one", { timeout: 60000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/o", { "a.ts": "x\n" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  await settled(() => app.switchProject(p.id));
  app.store.set({ command: { chip: "Everything" } });
  const view = await mount(h(App.Provider, { value: app }, h(CommandBox, {})));
  t.after(() => view.unmount());
  const input = view.root.querySelector<HTMLInputElement>("input[role=combobox]")!;
  const names = () => [...view.root.querySelectorAll(".command-row")].map((r) => r.querySelector(".ellipsis")?.textContent ?? "");
  // What people type, and the first thing it should find; null finds nothing,
  // where only scattered letters were there before ("merge" in "Move Run configurations to Float").
  const cases: [string, string | null][] = [
    ["theme", "Accent"], ["font", "Font size"], ["zoom", "Font size"], ["merge", null], ["rename", null],
    ["new terminal", "New shell"], ["open terminal", "New shell"], ["new shell", "New shell"], ["terminal", "New shell"],
    ["keyboard", "Keyboard shortcuts"], ["hotkeys", "Keyboard shortcuts"], ["keybindings", "Keyboard shortcuts"], ["shortcuts", "Keyboard shortcuts"],
    ["help", "Help"], ["new chat", "New session"], ["new agent", "New session"], ["start claude", "New session"],
    ["split", "Split right"], ["goto", "Go to symbol"], ["gts", "Go to symbol"], ["format", "Reformat files with the language server when they are saved"],
    ["find", "Find in files"], ["replace", "Replace in files"], ["commit", "Commit..."], ["push", "Push..."], ["branch", "Branches..."],
    ["worktree", "Worktrees"], ["quit", "Quit Flockdeck"], ["exit", "Quit Flockdeck"], ["restart", "Restart Flockdeck"], ["update", "Update Claude Code"],
    ["log out", "Sign-in"], ["sign in", "Sign in to Claude"], ["pair", "Pair a device"], ["devices", "Devices"], ["debug", "Debugging"],
    ["run", "Run to cursor"], ["test", "Test"], ["sidebar", "Files"], ["explorer", "Files"], ["file tree", "Files"], ["settings", "Settings"],
    ["stop claude", null], ["close tab", null], ["full screen", null], ["zen", null], ["palette", null], ["breakpoint", null],
  ];
  for (const [typed, first] of cases) {
    input.value = typed;
    await settled(() => input.dispatchEvent(new window.Event("input", { bubbles: true }) as unknown as Event));
    assert.equal(names()[0] ?? null, first, `${typed}: ${JSON.stringify(names().slice(0, 3))}`);
  }
});
