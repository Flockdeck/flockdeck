// The Branches popup, cherry-pick, revert and reset from the git log, the
// stash, and the card for an operation under way.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h, render } from "preact";
import { deskController } from "./deskapp.ts";
import { HostError } from "../src/net/transport.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { ChangesTool } from "../src/changes/Changes.tsx";
import { GitLogTab } from "../src/gitlog/GitLog.tsx";
import { StashesTab } from "../src/gitlog/Stashes.tsx";
import { CompareBranchesTab } from "../src/compare/CompareBranchesTab.tsx";
import type { Tab } from "../src/app/layout.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { rebaseRange } from "../src/gitlog/rebaseplan.ts";
import type { Role } from "../../proto/ts/proto.ts";
import { button, mount, settled, until, isOff } from "./dom.ts";

const id = "a".repeat(40);

const toast = (app: { state: { toast?: unknown } }) => app.state.toast as { text: string; action?: { label: string; run: () => void } };

async function setup(t: { after(f: () => unknown): void }, role: Role = "owner", minor?: number) {
  const host = new FakeHost();
  host.role = role;
  // An older host, to show what it cannot do.
  if (minor !== undefined) host.minor = minor;
  const project = host.addProject("orchard", "/work/orchard", { "a.txt": "a\n" });
  host.branches = ["main", "idea", "old"];
  host.remoteBranches = ["origin/feature"];
  host.commits = [{ id, parents: [], author: "Ada", email: "ada@example.com", date: "2026-03-01T10:00:00Z", subject: "A change" }];
  const app = deskController(createClient(host.connect), memoryStorage());
  await settled();
  app.store.set({ projectId: project.id, checkout: "" });
  await app.refreshStatus();
  const view = await mount(h(App.Provider, { value: app }, [h(ChangesTool, {}), h(Dialogs, {})]));
  t.after(async () => {
    await view.unmount();
    app.dispose();
  });
  await settled();
  return { host, app, view, projectId: project.id };
}

/** The dialog open in root, which must be there. */
const dialog = (root: HTMLElement) => {
  const d = root.querySelector<HTMLElement>('[role="dialog"]');
  assert.ok(d, "no dialog is open");
  return d;
};

/** Types text into the dialog's field. */
async function type(root: HTMLElement, text: string) {
  const field = dialog(root).querySelector<HTMLInputElement>("input")!;
  field.value = text;
  await settled(() => field.dispatchEvent(new Event("input", { bubbles: true })));
}

const sent = (host: FakeHost, method: string) => host.calls.filter((c) => c.method === method).map((c) => c.params);

async function openBranches(view: { root: HTMLElement }) {
  await settled(() => view.root.querySelector<HTMLButtonElement>('[aria-label^="Branches, on"]')!.click());
  await until(() => !!view.root.querySelector(".branch-list"));
}

test("a branch picked in the popup is checked out, and a remote one as a tracking branch", { timeout: 20000 }, async (t) => {
  const { host, view } = await setup(t);
  await openBranches(view);
  await settled(() => button(dialog(view.root), "idea").click());
  assert.equal(button(dialog(view.root), "idea").getAttribute("aria-pressed"), "true");
  await settled(() => button(dialog(view.root), "Check out").click());
  assert.deepEqual(sent(host, "vcs.switch").map((p) => [p.branch, p.remote]), [["idea", undefined]]);
  assert.ok(view.root.querySelector(".branch-list") === null, "the popup closed");

  await openBranches(view);
  await settled(() => button(dialog(view.root), "origin/feature").click());
  await settled(() => button(dialog(view.root), "Check out").click());
  assert.deepEqual(sent(host, "vcs.switch").at(-1), { projectId: sent(host, "vcs.switch")[0].projectId, checkout: "", branch: "origin/feature", remote: true });
});

test("deleting a merged branch asks nothing and offers Undo; one that is not merged is asked about first", { timeout: 20000 }, async (t) => {
  const { host, view, app } = await setup(t);
  host.unmerged.add("idea");
  await openBranches(view);
  await settled(() => button(dialog(view.root), "old").click());
  await settled(() => button(dialog(view.root), "Delete").click());
  assert.deepEqual(sent(host, "vcs.branchDelete").map((p) => [p.name, p.force]), [["old", false]], "no question first");
  assert.ok(!host.branches.includes("old"));
  const toast = app.state.toast as { text: string; action?: { label: string; run: () => void } };
  assert.equal(toast.action?.label, "Undo");
  await settled(() => toast.action!.run());
  assert.deepEqual(sent(host, "vcs.branchCreate").at(-1), { projectId: sent(host, "vcs.branchDelete")[0].projectId, checkout: "", name: "old", from: "abc1234" + "0".repeat(33) });
  assert.ok(host.branches.includes("old"), "Undo puts it back");

  if (!view.root.querySelector(".branch-list")) await openBranches(view);
  await settled(() => button(dialog(view.root), "idea").click());
  assert.ok(view.root.textContent!.includes("not merged into main"));
  await settled(() => button(dialog(view.root), "Delete").click());
  assert.ok(view.root.textContent!.includes("Delete idea anyway?"));
  assert.match(view.root.textContent!, /Undo, offered once it is gone, puts the branch back/);
  await settled(() => button(dialog(view.root), "Delete anyway").click());
  assert.deepEqual(sent(host, "vcs.branchDelete").slice(1).map((p) => p.force), [false, true]);
  assert.deepEqual(host.branches, ["main", "old"]);
  // The commits it held can be found again.
  assert.equal((app.state.toast as { text: string }).text, "Deleted idea at abc1234. git branch idea abc1234 restores it.");
});

test("the checked-out branch offers only a new branch and a rename; another offers merge and rebase onto it", { timeout: 20000 }, async (t) => {
  const { host, view } = await setup(t);
  await openBranches(view);
  const offered = () => [...view.root.querySelectorAll(".branch-actions button")].map((b) => b.textContent);
  await settled(() => button(dialog(view.root), "main").click());
  assert.deepEqual(offered(), ["New branch from here...", "Rename..."]);
  await settled(() => button(dialog(view.root), "old").click());
  assert.deepEqual(offered(), ["Check out", "New branch from here...", "Compare with main", "Merge into main", "Rebase main onto old", "Rename...", "Delete"]);
  await settled(() => button(dialog(view.root), "Rebase main onto old").click());
  assert.deepEqual(sent(host, "vcs.integrate").map((p) => [p.branch, p.rebase]), [["old", true]]);
});

test("a branch is compared with the current one: the commits each has alone, each opening the commit", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t);
  const commit = (id: string, subject: string) => ({ id, parents: [], author: "Ann", email: "ann@example.com", date: "2026-12-01T10:00:00Z", subject });
  host.compared = { onlyA: [commit("a".repeat(40), "Main fix")], onlyB: [commit("b".repeat(40), "Old work"), commit("c".repeat(40), "Older work")] };
  await openBranches(view);
  await settled(() => button(dialog(view.root), "old").click());
  await settled(() => button(dialog(view.root), "Compare with main").click());
  const tab = app.state.layout.groups.flatMap((g) => g.tabs).find((x) => x.kind === "compareBranches");
  assert.deepEqual(tab, { kind: "compareBranches", checkout: "", a: "main", b: "old" });
  const pane = await mount(h(App.Provider, { value: app }, h(CompareBranchesTab, { tab: tab as Extract<Tab, { kind: "compareBranches" }> })));
  t.after(() => pane.unmount());
  await until(() => pane.root.textContent!.includes("In old, not in main (2)"));
  assert.ok(pane.root.textContent!.includes("In main, not in old (1)"));
  assert.deepEqual(sent(host, "vcs.compareBranches").map((p) => [p.a, p.b]), [["main", "old"]]);
  await settled(() => button(pane.root, "Older work").click());
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "commit" && x.commit === "c".repeat(40))));
  // Swap turns the two sides round in the tab.
  await settled(() => button(pane.root, "Swap").click());
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "compareBranches" && x.a === "old" && x.b === "main")));
});

test("in Compare branches, the second picker takes the focus once the first branch is picked", { timeout: 20000 }, async (t) => {
  const { app } = await setup(t);
  const draw = (tab: Extract<Tab, { kind: "compareBranches" }>) => h(App.Provider, { value: app }, h(CompareBranchesTab, { tab }));
  const pane = await mount(draw({ kind: "compareBranches", checkout: "" }));
  t.after(() => pane.unmount());
  await until(() => pane.root.querySelectorAll("select").length === 2);
  const selects = () => [...pane.root.querySelectorAll("select")];
  assert.ok(document.activeElement === selects()[0]);
  await settled(() => render(h("div", null, draw({ kind: "compareBranches", checkout: "", a: "main" })), pane.root));
  assert.ok(document.activeElement === selects()[1]);
});

test("a branch is made from a commit in the git log, and a cherry-pick that stops opens its conflict", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t);
  const log = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => log.unmount());
  await settled();
  const menu = async (label: string) => {
    await settled(() => log.root.querySelector(".change")!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
    const item = [...log.root.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')].find((b) => b.textContent!.startsWith(label));
    assert.ok(item, `no ${label} item`);
    await settled(() => item.click());
  };
  await menu("New branch from here...");
  await type(view.root, "fix");
  await settled(() => button(dialog(view.root), "Create").click());
  assert.deepEqual(sent(host, "vcs.branchCreate").map((p) => [p.name, p.from, p.switch]), [["fix", id, true]]);

  host.stopOn = ["a.txt"];
  await menu("Cherry-pick");
  await until(() => app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "conflict" && x.path === "a.txt")));
  await until(() => view.root.textContent!.includes("Cherry-pick in progress"));
  await settled(() => button(view.root, "Abort cherry-pick").click());
  await settled(() => button(dialog(view.root), "Abort cherry-pick").click());
  assert.equal(sent(host, "vcs.abort").length, 1);
});

test("commits picked in the git log with Ctrl and Shift are cherry-picked or reverted together, in the log's order", { timeout: 20000 }, async (t) => {
  const { host, app } = await setup(t);
  const [b, c] = ["b".repeat(40), "c".repeat(40)];
  host.commits = [
    host.commits[0]!,
    { id: b, parents: [c], author: "Ada", email: "ada@example.com", date: "2026-02-01T10:00:00Z", subject: "Second" },
    { id: c, parents: [], author: "Ada", email: "ada@example.com", date: "2026-01-01T10:00:00Z", subject: "First" },
  ];
  const log = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => log.unmount());
  await until(() => log.root.querySelectorAll(".change").length === 3);
  const row = (i: number) => log.root.querySelectorAll<HTMLButtonElement>(".change-path")[i]!;
  await settled(() => row(2).dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, ctrlKey: true })));
  await settled(() => row(0).dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, shiftKey: true })));
  assert.equal(log.root.querySelectorAll(".change.is-selected").length, 3);
  assert.match(log.root.querySelector(".log-picked")!.textContent!, /3 commits selected/);
  assert.equal(app.activeTab()?.kind, undefined, "a click with Ctrl or Shift opens no commit");
  const menu = async (i: number) => {
    await settled(() => log.root.querySelectorAll(".change")[i]!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
    return [...log.root.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')];
  };
  // Ctrl and a click takes one back out.
  await settled(() => row(1).dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, ctrlKey: true })));
  const items = await menu(0);
  assert.deepEqual(items.map((x) => x.textContent), ["Compare these two", "Cherry-pick 2 commits", "Revert 2 commits", "Clear selection"]);
  await settled(() => items[1]!.click());
  assert.deepEqual(sent(host, "vcs.cherryPick").map((p) => p.commits), [[id, c]]);
  await until(() => log.root.querySelectorAll(".change.is-selected").length === 0);
  // From the keyboard, a row's menu adds it to the selection.
  const add = (await menu(1)).find((x) => x.textContent!.startsWith("Add to selection"))!;
  await settled(() => add.click());
  assert.equal(log.root.querySelectorAll(".change.is-selected").length, 1);
});

test("a commit is reverted from the git log, and the branch is reset to an older one after a question", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t);
  const older = "b".repeat(40);
  host.commits = [host.commits[0]!, { id: older, parents: [], author: "Ada", email: "ada@example.com", date: "2026-02-01T10:00:00Z", subject: "Older" }];
  const log = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => log.unmount());
  await settled();
  const offered = async (row: number) => {
    await settled(() => log.root.querySelectorAll(".change")[row]!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
    return [...log.root.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')];
  };
  // HEAD itself is not offered: a reset to it would change nothing.
  assert.ok(!(await offered(0)).some((b) => b.textContent === "Reset branch to here..."));
  await settled(() => (document.activeElement as HTMLElement | null)?.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
  const reset = (await offered(1)).find((b) => b.textContent === "Reset branch to here...")!;
  host.resetPreview = { branch: "main", commits: 3, unique: 2, files: ["a.txt", "b.txt"], filesTotal: 5 };
  await settled(() => reset.click());
  await until(() => !!view.root.querySelector('[role="dialog"]')?.textContent?.includes("3 commits leave main. 2 of them are on no other branch or tag."));
  assert.ok(dialog(view.root).textContent!.includes("Your files are not changed: the changes those commits made are left in them, unstaged."));
  assert.deepEqual(sent(host, "vcs.resetPreview").map((p) => [p.commit, p.expectedHead]), [[older, id]]);
  await settled(() => button(dialog(view.root), "Soft").click());
  assert.ok(dialog(view.root).textContent!.includes("stay staged"));
  await settled(() => button(dialog(view.root), "Hard").click());
  assert.ok(dialog(view.root).textContent!.includes("Your files become as they were at bbbbbbbb: the changes those commits made, and the uncommitted changes to 5 files (a.txt, b.txt and 3 more), are dropped."));
  assert.ok(dialog(view.root).textContent!.includes("Undo, offered after, moves the branch back to its commits; the uncommitted changes come back only from local history."));
  await settled(() => button(dialog(view.root), "Reset hard").click());
  await until(() => sent(host, "vcs.reset").length === 1);
  assert.deepEqual(sent(host, "vcs.reset").map((p) => [p.commit, p.mode, p.expectedHead]), [[older, "hard", id]]);
  // Undo resets back to where the branch was, in the same mode, while it is still where the reset left it.
  const toast = app.state.toast as { text: string; action?: { label: string; run: () => void } };
  assert.equal(toast.action?.label, "Undo");
  await settled(() => toast.action!.run());
  await until(() => sent(host, "vcs.reset").length === 2);
  assert.deepEqual(sent(host, "vcs.reset")[1] && [sent(host, "vcs.reset")[1].commit, sent(host, "vcs.reset")[1].mode, sent(host, "vcs.reset")[1].expectedHead], [id, "hard", older]);

  host.stopOn = ["a.txt"];
  const revert = (await offered(1)).find((b) => b.textContent === "Revert commit")!;
  await settled(() => revert.click());
  assert.deepEqual(sent(host, "vcs.revertCommit").map((p) => p.commits), [[older]]);
  await until(() => view.root.textContent!.includes("Revert in progress"));
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "conflict" && x.path === "a.txt")));
});

test("a reword whose whole message cannot be read says so, and reads it again when chosen again", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t);
  const [c1, base] = ["1", "0"].map((n) => n.repeat(40)) as [string, string];
  host.commits = [{ id: c1, parents: [base], author: "Ada", email: "ada@example.com", date: "2026-03-01T10:00:00Z", subject: "One" }, { id: base, parents: [], author: "Ada", email: "ada@example.com", date: "2026-03-01T10:00:00Z", subject: "Base" }];
  host.bodies.set(c1, "One\n\nWith a body");
  const log = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => log.unmount());
  await settled();
  await settled(() => log.root.querySelectorAll(".change")[1]!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  await settled(() => [...log.root.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')].find((b) => b.textContent === "Rebase the commits after this...")!.click());
  await until(() => !!view.root.querySelector(".rebase-steps"));
  const field = <T extends HTMLElement>(label: string) => {
    const l = [...dialog(view.root).querySelectorAll("label")].find((x) => x.textContent === label)!;
    return dialog(view.root).querySelector(`[id="${l.htmlFor}"]`) as T;
  };
  const choose = (value: string) =>
    settled(() => {
      const el = field<HTMLSelectElement>("What to do with One");
      el.value = value;
      el.dispatchEvent(new Event("input", { bubbles: true }));
    });
  host.failing.add("vcs.show");
  await choose("reword");
  await until(() => dialog(view.root).textContent!.includes("The rest of its message could not be read"));
  host.failing.delete("vcs.show");
  await choose("pick");
  await choose("reword");
  await until(() => field<HTMLTextAreaElement>("New message for One").value === "One\n\nWith a body");
  assert.ok(!dialog(view.root).textContent!.includes("could not be read"));
});

test("commits are reordered, reworded and dropped in the rebase dialog, and pushed ones are rewritten only after a second question", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t);
  const [c1, c2, c3, base] = ["1", "2", "3", "0"].map((n) => n.repeat(40)) as [string, string, string, string];
  const commit = (id: string, parent: string, subject: string) => ({ id, parents: [parent], author: "Ada", email: "ada@example.com", date: "2026-03-01T10:00:00Z", subject });
  host.commits = [commit(c3, c2, "Three"), commit(c2, c1, "Two"), commit(c1, base, "One"), { ...commit(base, "", "Base"), parents: [] }];
  const log = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => log.unmount());
  await settled();
  const offered = async (row: number) => {
    await settled(() => log.root.querySelectorAll(".change")[row]!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
    return [...log.root.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')];
  };
  assert.ok(!(await offered(0)).some((b) => b.textContent === "Rebase the commits after this..."));
  await settled(() => (document.activeElement as HTMLElement | null)?.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
  const start = (await offered(3)).find((b) => b.textContent === "Rebase the commits after this...")!;
  await settled(() => start.click());
  await until(() => !!view.root.querySelector(".rebase-steps"));
  const field = <T extends HTMLElement>(label: string) => {
    const l = [...dialog(view.root).querySelectorAll("label")].find((x) => x.textContent === label);
    assert.ok(l, "no field " + label);
    return dialog(view.root).querySelector(`[id="${l.htmlFor}"]`) as T;
  };
  const choose = (label: string, value: string) =>
    settled(() => {
      const el = field<HTMLSelectElement>(label);
      el.value = value;
      el.dispatchEvent(new Event("input", { bubbles: true }));
    });
  const subjects = () => [...view.root.querySelectorAll(".rebase-step .rebase-head .grow")].map((e) => e.textContent!.slice(9));
  assert.deepEqual(subjects(), ["One", "Two", "Three"]);
  assert.ok(dialog(view.root).textContent!.includes("Nothing would change"));

  await settled(() => view.root.querySelector<HTMLButtonElement>('[aria-label="Up: move Three earlier"]')!.click());
  assert.deepEqual(subjects(), ["One", "Three", "Two"]);
  assert.equal(dialog(view.root).querySelector("[role=status]")!.textContent, "Moved Three to 2 of 3.");
  // Moved to the top, its Up is disabled, so the focus goes to its Down.
  const up = view.root.querySelector<HTMLButtonElement>('[aria-label="Up: move Three earlier"]')!;
  up.focus();
  await settled(() => up.click());
  assert.deepEqual(subjects(), ["Three", "One", "Two"]);
  // assert.ok, not assert.equal: a failing equal prints both elements whole.
  assert.ok(document.activeElement === view.root.querySelector('[aria-label="Down: move Three later"]'), "the focus is not on Down but on " + (document.activeElement?.getAttribute("aria-label") ?? document.activeElement?.className ?? document.activeElement?.tagName));
  await settled(() => view.root.querySelector<HTMLButtonElement>('[aria-label="Down: move Three later"]')!.click());
  host.bodies.set(c1, "One\n\nWith a body");
  await choose("What to do with One", "reword");
  await until(() => field<HTMLTextAreaElement>("New message for One").value === "One\n\nWith a body");
  const message = field<HTMLTextAreaElement>("New message for One");
  message.value = "One, again";
  await settled(() => message.dispatchEvent(new Event("input", { bubbles: true })));
  await choose("What to do with Two", "drop");

  host.pushedCommits = 1;
  host.stopOn = ["a.txt"];
  await settled(() => button(dialog(view.root), "Rebase").click());
  await until(() => dialog(view.root).textContent!.includes("Rewrite commits that are pushed?"));
  assert.ok(dialog(view.root).textContent!.includes("1 of these commits are on origin/main already"));
  await settled(() => button(dialog(view.root), "Rewrite them").click());
  const calls = sent(host, "vcs.rebase");
  assert.deepEqual(calls.map((p) => p.rewrite), [undefined, true]);
  assert.deepEqual(calls[1]!.steps, [
    { commit: c1, action: "reword", message: "One, again" },
    { commit: c3, action: "pick" },
    { commit: c2, action: "drop" },
  ]);
  assert.deepEqual([calls[1]!.onto, calls[1]!.expectedHead], [base, c3]);
  await until(() => view.root.textContent!.includes("Rebase in progress"));
});

test("the Push dialog lists what goes, and replaces rewritten commits only with a lease, after a warning", { timeout: 20000 }, async (t) => {
  const { host, view, projectId } = await setup(t);
  const old = "c".repeat(40);
  const info = (id: string, subject: string) => ({ id, parents: [], author: "Ada", email: "ada@example.com", date: "2026-03-01T10:00:00Z", subject });
  host.pushPlan = { branch: "main", remote: "origin", target: "main", commits: [info(id, "A change, amended")], replaced: [info(old, "A change")], lease: old };
  const openPush = async () => {
    await settled(() => button(view.root, "Push...").click());
    await until(() => !!view.root.querySelector('[role="dialog"]')?.textContent?.includes("As of the last fetch"));
  };
  await openPush();
  const d = dialog(view.root);
  assert.ok(d.textContent!.includes("This replaces commits on origin/main"));
  assert.ok(d.querySelector('[aria-label="Commits the push replaces on origin/main"]')!.textContent!.includes("A change"));
  assert.ok(d.querySelector('[aria-label="Commits the push sends"]')!.textContent!.includes("A change, amended"));
  assert.ok(![...d.querySelectorAll("button")].some((b) => b.textContent === "Push"), "a plain push is not offered");
  host.pushRisk = "push.followTags sends tags with the push";
  await settled(() => button(d, "Force push with lease").click());
  await until(() => !!view.root.querySelector('[role="dialog"]')?.textContent?.includes("Push anyway"));
  await settled(() => button(dialog(view.root), "Push anyway").click());
  assert.deepEqual(
    sent(host, "vcs.push").map((p) => [p.lease, p.confirm]),
    [[old, undefined], [old, "push.followTags sends tags with the push"]],
  );

  host.pushRisk = undefined;
  host.pushPlan = { branch: "idea", remote: "origin", target: "idea", newBranch: true, commits: [info(id, "A change")], replaced: [] };
  await openPush();
  assert.ok(dialog(view.root).textContent!.includes("a branch the remote does not have yet"));
  await settled(() => dialog(view.root).querySelector<HTMLInputElement>('input[type="checkbox"]')!.click());
  await settled(() => button(dialog(view.root), "Push").click());
  assert.deepEqual(sent(host, "vcs.push").at(-1), { projectId, checkout: "", noUpstream: true });

  host.pushPlan = { branch: "main", remote: "origin", target: "main", commits: [], replaced: [] };
  await openPush();
  assert.ok(dialog(view.root).textContent!.includes("No new commits to send"));
  assert.equal(isOff(button(dialog(view.root), "Push")), true);
});

test("tags label their commits in the git log, are made from it, and are pushed and deleted from the popup", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t);
  host.tags = [{ name: "v1", commit: id }, { name: "v0", commit: id, annotated: true, subject: "First cut" }];
  const log = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => log.unmount());
  await until(() => log.root.querySelectorAll(".tag-label").length === 2);
  assert.deepEqual([...log.root.querySelectorAll(".tag-label")].map((e) => e.textContent), ["v1", "v0"]);

  await settled(() => log.root.querySelector(".change")!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  await settled(() => [...log.root.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')].find((b) => b.textContent === "New tag here...")!.click());
  await until(() => !!view.root.querySelector('[role="dialog"]')?.textContent?.includes("New tag on"));
  const fill = (label: string, value: string) =>
    settled(() => {
      const l = [...dialog(view.root).querySelectorAll("label")].find((x) => x.textContent === label)!;
      const el = dialog(view.root).querySelector(`[id="${l.htmlFor}"]`) as HTMLInputElement;
      el.value = value;
      el.dispatchEvent(new Event("input", { bubbles: true }));
    });
  await fill("Tag name", "v2");
  await fill("Message (makes an annotated tag)", "Release two");
  await settled(() => button(dialog(view.root), "Create").click());
  assert.deepEqual(sent(host, "vcs.tagCreate").map((p) => [p.name, p.commit, p.message]), [["v2", id, "Release two"]]);

  await openBranches(view);
  assert.ok(dialog(view.root).textContent!.includes("First cut"));
  await settled(() => button(dialog(view.root), "v1").click());
  await settled(() => button(dialog(view.root), "Push tag").click());
  assert.deepEqual(sent(host, "vcs.tagPush").map((p) => p.name), ["v1"]);
  await settled(() => button(dialog(view.root), "Delete here and on the remote...").click());
  assert.equal(sent(host, "vcs.tagDelete").length, 0, "a delete on the remote is asked about first");
  assert.ok(dialog(view.root).textContent!.includes("Delete v1 on the remote too?"));
  assert.ok(dialog(view.root).textContent!.includes("This cannot be undone."));
  await settled(() => button(dialog(view.root), "Delete on the remote").click());
  assert.deepEqual(sent(host, "vcs.tagDelete").map((p) => [p.name, p.remote]), [["v1", true]]);
  assert.equal(toast(app).action, undefined, "nothing puts a tag back on the remote");

  // Here, the host keeps what the tag held, so it goes at once and Undo puts it back as it was.
  await openBranches(view);
  await settled(() => button(dialog(view.root), "v0").click());
  await settled(() => button(dialog(view.root), "Delete").click());
  await until(() => toast(app).text === "Deleted the tag v0.");
  assert.deepEqual(sent(host, "vcs.tagDelete").at(-1)!.remote, undefined);
  assert.ok(!host.tags.some((x) => x.name === "v0"));
  await settled(() => toast(app).action!.run());
  await until(() => toast(app).text === "The tag v0 is back.");
  assert.deepEqual(sent(host, "vcs.tagRestore").map((p) => [p.name, p.object]), [["v0", "7a90" + id.slice(4)]]);
  assert.ok(host.tags.some((x) => x.name === "v0" && x.annotated && x.subject === "First cut"));
});

test("on a host before minor 19, deleting a tag or dropping a stash asks first and says it cannot be undone", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t, "owner", 18);
  host.tags = [{ name: "v1", commit: id }];
  host.stashList = [{ id: "s1", message: "On main: half done", date: "2026-03-01T10:00:00Z" }];
  await openBranches(view);
  await settled(() => button(dialog(view.root), "v1").click());
  await settled(() => button(dialog(view.root), "Delete...").click());
  assert.match(dialog(view.root).textContent!, /Only the tag here is deleted\. If it was pushed, the remote keeps it\. This cannot be undone\./);
  await settled(() => button(dialog(view.root), "Delete").click());
  await until(() => toast(app).text === "Deleted the tag v1.");
  assert.equal(toast(app).action, undefined);

  const tab = await mount(h(App.Provider, { value: app }, [h(StashesTab, { checkout: "" }), h(Dialogs, {})]));
  t.after(() => tab.unmount());
  await until(() => tab.root.textContent!.includes("On main: half done"));
  await settled(() => button(tab.root, "Drop...").click());
  assert.match(dialog(tab.root).textContent!, /Its changes are lost, and this cannot be undone\./);
  await settled(() => button(dialog(tab.root), "Drop").click());
  await until(() => !tab.root.textContent!.includes("On main: half done"));
  assert.equal(sent(host, "vcs.stashRestore").length, 0);
});

test("a pull that cannot fast-forward asks merge or rebase, keeps it for the project on the host, and a stop shows the card", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t);
  host.diverged = true;
  host.stopOn = ["a.txt"];
  await settled(() => button(view.root, "Pull").click());
  await until(() => !!view.root.querySelector('[role="dialog"]')?.textContent?.includes("Merge or rebase?"));
  await settled(() => button(dialog(view.root), "Rebase").click());
  await until(() => view.root.textContent!.includes("Rebase in progress"));
  assert.deepEqual(sent(host, "vcs.pull").map((p) => p.mode), [undefined, "rebase"]);
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "conflict" && x.path === "a.txt")));
  await settled(() => button(view.root, "Abort rebase").click());
  await settled(() => button(dialog(view.root), "Abort rebase").click());

  host.stopOn = [];
  await until(() => view.root.textContent!.includes("Pull rebases here."));
  assert.deepEqual(sent(host, "projects.setPullMode").map((p) => p.mode), ["rebase"], "kept on the host, not in this browser");
  await settled(() => button(view.root, "Pull").click());
  assert.equal(sent(host, "vcs.pull").at(-1)!.mode, undefined, "the host uses the kept mode");
  assert.ok(view.root.querySelector('[role="dialog"]') === null, "asked once, then kept");

  await settled(() => button(view.root, "Ask again").click());
  assert.ok(!view.root.textContent!.includes("Pull rebases here."));
  await settled(() => button(view.root, "Pull").click());
  await until(() => !!view.root.querySelector('[role="dialog"]')?.textContent?.includes("Merge or rebase?"));
  await settled(() => button(dialog(view.root), "Fetch only").click());
  assert.equal(sent(host, "vcs.fetch").length, 1);
  assert.deepEqual(sent(host, "projects.setPullMode").map((p) => p.mode), ["rebase", undefined]);
  assert.deepEqual(sent(host, "vcs.pull").map((p) => p.mode), [undefined, "rebase", undefined, undefined]);
});

test("only a straight line of ordinary commits from HEAD is offered for a rebase", () => {
  const c = (id: string, ...parents: string[]) => ({ id, parents, author: "", email: "", date: "", subject: id });
  assert.deepEqual(rebaseRange([c("b", "a"), c("a", "o"), c("o")], "o")?.map((x) => x.id), ["b", "a"]);
  assert.equal(rebaseRange([c("m", "a", "x"), c("a", "o"), c("o")], "o"), undefined);
  assert.equal(rebaseRange([c("b", "x"), c("a", "o"), c("o")], "o"), undefined);
  assert.equal(rebaseRange([c("b", "a"), c("a")], "b"), undefined);
});

test("a rebase under way is continued from its card, and the commit box waits for it", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t);
  host.operation = "rebase";
  await settled(() => app.refreshStatus());
  assert.ok(view.root.textContent!.includes("Rebase in progress"));
  assert.ok(isOff(button(view.root, "Commit")));
  await settled(() => button(view.root, "Continue rebase").click());
  assert.equal(sent(host, "vcs.continue").length, 1);
  assert.ok(!view.root.textContent!.includes("Rebase in progress"));
});

test("Continue on the last commit of a rebase offers its message for review, with Amend", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t);
  host.operation = "rebase";
  host.progress = { commit: "c".repeat(40), subject: "Fix", step: 3, total: 3, left: 0 };
  await settled(() => app.refreshStatus());
  await settled(() => button(view.root, "Continue rebase").click());
  await until(() => app.state.toast?.text === "The rebase is done.");
  const action = app.state.toast!.action!;
  assert.equal(action.label, "Edit its message");
  await settled(() => action.run());
  await until(() => !!app.state.amending);
  assert.equal(app.state.commitMessage, host.headMessage);
});

test("a rebase stopped on conflicts opens the next conflicting file from its card, and continues only once none is left", { timeout: 20000 }, async (t) => {
  const { host, app, view, projectId } = await setup(t);
  host.operation = "rebase";
  host.changes.set(projectId, [{ path: "a.txt", index: "U", worktree: "U", conflict: true }]);
  await settled(() => app.refreshStatus());
  assert.match(view.root.textContent!, /1 file still conflicts\./);
  assert.equal(button(view.root, "Continue rebase").getAttribute("aria-disabled"), "true");
  await settled(() => button(view.root, "Resolve next conflict").click());
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "conflict" && x.path === "a.txt")));
  host.changes.set(projectId, [{ path: "a.txt", index: "M", worktree: ".", conflict: false }]);
  await settled(() => app.refreshStatus());
  assert.equal(view.root.textContent!.includes("Resolve next conflict"), false);
  assert.notEqual(button(view.root, "Continue rebase").getAttribute("aria-disabled"), "true");
});

test("an operation that works through commits says where it stopped, and skips that commit after a question", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t);
  host.operation = "cherry-pick";
  host.progress = { commit: "b".repeat(40), subject: "Add two", left: 1 };
  await settled(() => app.refreshStatus());
  assert.match(view.root.textContent!, /Stopped at bbbbbbbb Add two, with 1 more commit to apply\./);
  assert.ok(button(view.root, "Continue cherry-pick"));
  await settled(() => button(view.root, "Skip commit").click());
  assert.match(dialog(view.root).textContent!, /Its changes are left out, and the cherry-pick goes on with the next commit\./);
  await settled(() => button(dialog(view.root), "Skip commit").click());
  await until(() => sent(host, "vcs.skip").length === 1);
  await until(() => !view.root.textContent!.includes("Cherry-pick in progress"));
  host.operation = "rebase";
  host.progress = { commit: "c".repeat(40), subject: "Fix", step: 2, total: 5, left: 3 };
  await settled(() => app.refreshStatus());
  assert.match(view.root.textContent!, /Stopped at cccccccc Fix, commit 2 of 5\./);
});

test("changes are stashed with a message and brought back from the Stashes tab", { timeout: 20000 }, async (t) => {
  const { host, app, view, projectId } = await setup(t);
  host.changes.set(projectId, [{ path: "a.txt", index: ".", worktree: "M", conflict: false }]);
  await settled(() => app.refreshStatus());
  await settled(() => button(view.root, "Stash...").click());
  await type(view.root, "half done");
  await settled(() => button(dialog(view.root), "Stash").click());
  assert.deepEqual(sent(host, "vcs.stash").map((p) => p.message), ["half done"]);

  const tab = await mount(h(App.Provider, { value: app }, [h(StashesTab, { checkout: "" }), h(Dialogs, {})]));
  t.after(() => tab.unmount());
  await settled();
  assert.ok(tab.root.textContent!.includes("On main: half done"));
  // Drop goes at once, as the host returns the stash, and Undo puts it back on the list.
  await settled(() => button(tab.root, "Drop").click());
  assert.ok(tab.root.querySelector('[role="dialog"]') === null, "a drop that Undo takes back is not asked about");
  await until(() => !tab.root.textContent!.includes("On main: half done"));
  assert.equal(toast(app).text, "Dropped the stash On main: half done.");
  await settled(() => toast(app).action!.run());
  await until(() => tab.root.textContent!.includes("On main: half done"));
  assert.deepEqual(sent(host, "vcs.stashRestore").map((p) => [p.commit, p.message]), [[sent(host, "vcs.stashDrop")[0].id, "On main: half done"]]);
  await settled(() => button(tab.root, "Apply").click());
  await settled(() => button(tab.root, "Pop").click());
  assert.deepEqual(sent(host, "vcs.unstash").map((p) => p.keep), [true, false]);
});

test("a Watch device is offered no branch, stash or cherry-pick actions", { timeout: 20000 }, async (t) => {
  const { app, view } = await setup(t, "watch");
  assert.ok(view.root.querySelector('[aria-label^="Branches"]') === null);
  assert.ok(!view.root.textContent!.includes("Stash"));
  const log = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => log.unmount());
  await settled();
  await settled(() => log.root.querySelector(".change")!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  const labels = [...log.root.querySelectorAll('[role="menuitem"]')].map((b) => b.textContent);
  assert.ok(labels.length > 0 && !labels.some((l) => /Cherry-pick|New branch|Revert|Reset/.test(l!)), String(labels));
  // Comparing branches only reads.
  await settled(() => button(view.root, "Compare branches...").click());
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "compareBranches" && x.a === "main")));
});

test("a branch name that would reorder itself is shown with the character spelled out, and sent as it is", { timeout: 20000 }, async (t) => {
  const { host, view, app } = await setup(t);
  host.branches = ["main", "fix‮dlo"];
  await openBranches(view);
  await settled(() => button(dialog(view.root), "fix\\u{202e}dlo").click());
  await settled(() => button(dialog(view.root), "Delete").click());
  assert.deepEqual(sent(host, "vcs.branchDelete").map((p) => p.name), ["fix‮dlo"]);
  assert.match((app.state.toast as { text: string }).text, /^Deleted fix\\u\{202e\}dlo at /, "said with the character spelled out");
});

test("a checkout git refuses over uncommitted changes offers to stash them and check out", { timeout: 20000 }, async (t) => {
  const { host, app, view } = await setup(t);
  // The first switch is refused as git refuses it; the one after the stash goes through.
  const call = app.transport.call.bind(app.transport);
  let refused = false;
  app.transport.call = (async (method: string, params: unknown) => {
    if (method === "vcs.switch" && !refused) {
      refused = true;
      throw new HostError("git", "git switch failed", "error: Your local changes to the following files would be overwritten by checkout:\n\ta.txt\nPlease commit your changes or stash them before you switch branches.");
    }
    return call(method as never, params as never);
  }) as typeof app.transport.call;
  await openBranches(view);
  await settled(() => button(dialog(view.root), "idea").click());
  await settled(() => button(dialog(view.root), "Check out").click());
  await until(() => !!view.root.querySelector('[role="dialog"]')?.textContent?.includes("Stash your changes and check out idea?"));
  await settled(() => button(dialog(view.root), "Stash and check out").click());
  await until(() => host.branch === "idea");
  assert.deepEqual(sent(host, "vcs.stash").map((p) => p.message), ["Before checking out idea"]);
});

test("a checkout with uncommitted changes asks first whether they come along or are stashed, and says which it did", { timeout: 20000 }, async (t) => {
  const { host, app, view, projectId } = await setup(t);
  host.changes.set(projectId, [{ path: "a.txt", index: " ", worktree: "M", conflict: false }]);
  await app.refreshStatus();
  await openBranches(view);
  await settled(() => button(dialog(view.root), "idea").click());
  await settled(() => button(dialog(view.root), "Check out").click());
  await until(() => !!view.root.querySelector('[role="dialog"]')?.textContent?.includes("Check out idea with your uncommitted changes?"));
  assert.ok(dialog(view.root).textContent!.includes("1 file has uncommitted changes."));
  assert.equal(host.branch, "main", "nothing is checked out before the choice");
  await settled(() => button(dialog(view.root), "Bring them").click());
  await until(() => host.branch === "idea");
  assert.deepEqual(sent(host, "vcs.stash"), [], "brought, not stashed");
  await until(() => app.state.toast?.text === "Checked out idea. Your uncommitted changes came with it.");

  await openBranches(view);
  await settled(() => button(dialog(view.root), "old").click());
  await settled(() => button(dialog(view.root), "Check out").click());
  await until(() => !!view.root.querySelector('[role="dialog"]')?.textContent?.includes("Check out old with your uncommitted changes?"));
  await settled(() => button(dialog(view.root), "Stash and check out").click());
  await until(() => host.branch === "old");
  assert.deepEqual(sent(host, "vcs.stash").map((p) => p.message), ["Before checking out old"]);
});

/** Three commits, newest first, the log of setup's host. */
const three = (host: FakeHost) => {
  const [b, c] = ["b".repeat(40), "c".repeat(40)];
  host.commits = [
    host.commits[0]!,
    { id: b, parents: [c], author: "Ada", email: "ada@example.com", date: "2026-02-01T10:00:00Z", subject: "Second" },
    { id: c, parents: [], author: "Ada", email: "ada@example.com", date: "2026-01-01T10:00:00Z", subject: "First" },
  ];
  host.commitsFiles = [{ path: "a.txt", status: "M" }];
  return { b, c };
};

test("two commits picked in the log are compared, older to newer, and each file opens with the older on the left", { timeout: 20000 }, async (t) => {
  const { host, app } = await setup(t);
  const { c } = three(host);
  const log = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => log.unmount());
  await until(() => log.root.querySelectorAll(".change").length === 3);
  const row = (i: number) => log.root.querySelectorAll<HTMLButtonElement>(".change-path")[i]!;
  await settled(() => row(2).dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, ctrlKey: true })));
  assert.match(log.root.querySelector(".log-picked")!.textContent!, /1 commit selected\. Open the menu of one of them to cherry-pick or revert them\./);
  await settled(() => row(0).dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, ctrlKey: true })));
  assert.match(log.root.querySelector(".log-picked")!.textContent!, /2 commits selected\. Open the menu of one of them to compare, cherry-pick or revert them\./);
  await settled(() => log.root.querySelectorAll(".change")[0]!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  await settled(() => [...log.root.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')].find((x) => x.textContent === "Compare these two")!.click());
  const tab = app.activeTab();
  assert.deepEqual(tab, { kind: "compareCommits", checkout: "", from: c, ref: id }, "the older is from, whichever was picked first");

  const { CompareCommitsTab } = await import("../src/compare/CompareTreeTab.tsx");
  const view = await mount(h(App.Provider, { value: app }, h(CompareCommitsTab, { tab: tab as Extract<Tab, { kind: "compareCommits" }> })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".compare-notes"));
  assert.equal(view.root.querySelector(".compare-notes")!.textContent, `Files that differ from commit ${c.slice(0, 8)}, the older, to commit ${id.slice(0, 8)}, the newer. Each opens with commit ${c.slice(0, 8)} on the left.`);
  assert.deepEqual(sent(host, "vcs.worktreeDiff").at(-1), { projectId: app.state.projectId, checkout: "", ref: id, from: c });
  await settled(() => button(view.root, "a.txt").click());
  assert.deepEqual(app.activeTab(), { kind: "compareRef", path: "a.txt", checkout: "", ref: c, topAt: id });
});

test("a Watch device picks two commits and compares them, and is offered nothing that changes the branch", { timeout: 20000 }, async (t) => {
  const { host, app } = await setup(t, "watch");
  three(host);
  const log = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => log.unmount());
  await until(() => log.root.querySelectorAll(".change").length === 3);
  const menu = async (i: number) => {
    await settled(() => log.root.querySelectorAll(".change")[i]!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
    return [...log.root.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')];
  };
  /** Opens row i's menu and picks the item that starts with label. */
  const choose = async (i: number, label: string) => {
    const item = (await menu(i)).find((x) => x.textContent!.startsWith(label))!;
    await settled(() => item.click());
  };
  // The menu picks too, as on a phone with no Ctrl.
  await choose(1, "Add to selection");
  assert.match(log.root.querySelector(".log-picked")!.textContent!, /1 commit selected\. Add another to compare the two\./);
  await choose(2, "Add to selection");
  assert.deepEqual((await menu(1)).map((x) => x.textContent), ["Compare these two", "Clear selection"]);
});

test("a host from before the comparing of two commits is not offered it", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.minor = 15;
  const project = host.addProject("orchard", "/work/orchard", { "a.txt": "a\n" });
  host.commits = [{ id, parents: [], author: "Ada", email: "ada@example.com", date: "2026-03-01T10:00:00Z", subject: "A change" }];
  three(host);
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projectId: project.id, checkout: "" });
  const log = await mount(h(App.Provider, { value: app }, h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } })));
  t.after(() => log.unmount());
  await until(() => log.root.querySelectorAll(".change").length === 3);
  const row = (i: number) => log.root.querySelectorAll<HTMLButtonElement>(".change-path")[i]!;
  await settled(() => row(0).dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, ctrlKey: true })));
  await settled(() => row(1).dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, ctrlKey: true })));
  await settled(() => log.root.querySelectorAll(".change")[0]!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  assert.ok(![...log.root.querySelectorAll('[role="menuitem"]')].some((x) => x.textContent === "Compare these two"));
});

test("on the phone, two commits picked from the log's menu are compared on top of it, and Back returns to the log", { timeout: 20000 }, async (t) => {
  const { host, app } = await setup(t);
  const { c } = three(host);
  const { Histories } = await import("../src/phone/files/Histories.tsx");
  const view = await mount(h(App.Provider, { value: app }, h(Histories, { first: { kind: "gitLog", checkout: "" }, onClose: () => {}, onOpenFile: () => {} })));
  t.after(() => view.unmount());
  await until(() => view.root.querySelectorAll(".change").length === 3);
  const menu = async (i: number) => {
    await settled(() => view.root.querySelectorAll(".change")[i]!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
    return [...view.root.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')];
  };
  /** Opens row i's menu and picks the item that starts with label. */
  const choose = async (i: number, label: string) => {
    const item = (await menu(i)).find((x) => x.textContent!.startsWith(label))!;
    await settled(() => item.click());
  };
  await choose(0, "Add to selection");
  await choose(2, "Add to selection");
  await choose(0, "Compare these two");
  await until(() => !!view.root.querySelector(".compare-notes"));
  assert.match(view.root.querySelector(".compare-notes")!.textContent!, new RegExp(`from commit ${c.slice(0, 8)}, the older, to commit ${id.slice(0, 8)}, the newer`));
  await settled(() => button(view.root, "Back").click());
  await until(() => view.root.querySelectorAll(".change").length === 3);
});

test("the git log and stashes of the main folder follow a change the host sends without a checkout", { timeout: 20000 }, async (t) => {
  const { host, app, projectId } = await setup(t);
  const log = await mount(h(App.Provider, { value: app }, [h(GitLogTab, { tab: { kind: "gitLog", checkout: "" } }), h(StashesTab, { checkout: "" })]));
  t.after(() => log.unmount());
  await until(() => log.root.textContent!.includes("A change") && log.root.textContent!.includes("No stashes"));
  host.commits = [{ ...host.commits[0]!, id: "d".repeat(40), subject: "Later" }, ...host.commits];
  host.stashList = [{ id: "s9", message: "On main: put aside", date: "2026-03-01T10:00:00Z" }];
  // As the host sends it for the main folder: no checkout at all.
  host.emit("vcs.changed", { projectId });
  await until(() => log.root.textContent!.includes("Later") && log.root.textContent!.includes("On main: put aside"));
});
