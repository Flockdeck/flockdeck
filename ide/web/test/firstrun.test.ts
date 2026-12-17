// A new user's first steps: what blocks a session and the next step, the
// empty states that say what to do, and the defaults of the first session.
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { claudeBlocker } from "../src/claude/blocker.ts";
import { SignInHelp } from "../src/claude/SignIn.tsx";
import { Stripe } from "../src/app/ToolWindow.tsx";
import { EditorArea, folderKindText } from "../src/app/EditorArea.tsx";
import { NewSession } from "../src/sessions/new/NewSession.tsx";
import { effortHint, modeHint, noCommitText, notGitText, permissionModes } from "../src/sessions/model.ts";
import { roleHint, teamStartHint } from "../src/team/model.ts";
import { PhoneShell } from "../src/phone/app/PhoneShell.tsx";
import { statusText } from "../src/settings/claude/model.ts";
import { button, mount, settled, until, window } from "./dom.ts";

async function desk(t: { after(f: () => unknown): void }, host = new FakeHost(), px = 1440) {
  const app = deskController(createClient(host.connect), memoryStorage(), px);
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projects);
  return { host, app };
}

test("what blocks a session is said with its fix, and the phone is not offered a sign-in it cannot run", () => {
  assert.equal(claudeBlocker(undefined, "box"), undefined, "nothing is said while unknown");
  assert.equal(claudeBlocker({ installed: true, version: "2.1.300", signedIn: true }, "box"), undefined);
  // Signed in or not is unknown: claude did not say, so nothing blocks.
  assert.equal(claudeBlocker({ installed: true, version: "2.1.300" }, "box"), undefined);
  const missing = claudeBlocker({ installed: false }, "box")!;
  assert.equal(missing.kind, "install");
  assert.equal(missing.title, "Claude Code isn't installed on box");
  // Read on a phone, it says the install goes on the machine.
  assert.match(missing.text, /Install it on box from https:\/\/code\.claude\.com\/docs\/en\/setup, then choose Check again\./);
  // An install the host's PATH does not cover stays unfound until a restart, as the host says too.
  // The host looks where the installers put it at each check: no restart.
  assert.match(missing.text, /then choose Check again\.$/);
  assert.doesNotMatch(missing.text, /restart/i);
  const out = claudeBlocker({ installed: true, version: "2.1.300", signedIn: false }, "box")!;
  assert.equal(out.title, "Claude Code isn't signed in on box");
  assert.match(out.text, /Sign in here, or run claude auth login in a terminal on box\./);
  assert.match(claudeBlocker({ installed: true, signedIn: false }, "box", false)!.text, /Sign in from Flockdeck on box/);
});

test("a Claude Code too old to run is said before New session, with claude update, signed in or not", () => {
  for (const signedIn of [true, false]) {
    const old = claudeBlocker({ installed: true, version: "2.1.100", signedIn, needs: "2.1.269" }, "box")!;
    assert.equal(old?.kind, "update", `signed in: ${signedIn}`);
    assert.equal(old.title, "Claude Code 2.1.100 is too old on box");
    assert.equal(old.text, "Flockdeck needs 2.1.269 or later. Update it in a terminal here, then choose Check again.");
  }
  // The phone cannot open a terminal on the machine, so it is told the command.
  assert.equal(claudeBlocker({ installed: true, version: "2.1.100", needs: "2.1.269" }, "box", false)!.text, "Flockdeck needs 2.1.269 or later. Run claude update in a terminal on box, then choose Check again.");
  assert.equal(statusText({ installed: true, version: "2.1.100", signedIn: true, needs: "2.1.269" }), "2.1.100, too old: needs 2.1.269, signed in");
  // On another provider it still runs Claude Code, so it still has to be new enough.
  assert.equal(claudeBlocker({ installed: true, version: "2.1.100", needs: "2.1.269" }, "box", true, "Local")?.kind, "update");
});

test("any key Claude Code signs in with counts as signed in, a project's key only for that project", { timeout: 20000 }, async (t) => {
  assert.equal(claudeBlocker({ installed: true, version: "2.1.300", signedIn: false, apiKey: true }, "box"), undefined);
  assert.equal(statusText({ installed: true, version: "2.1.300", signedIn: false, apiKey: true }), "2.1.300, an API key is set");
  const host = new FakeHost();
  host.signedIn = false;
  const keyed = host.addProject("orchard", "/work/orchard");
  const other = host.addProject("meadow", "/work/meadow");
  host.keys = [{ name: "ANTHROPIC_API_KEY", projectId: keyed.id, masked: "sk-ant-…9fQ2" }];
  const { app } = await desk(t, host);
  await settled(() => app.switchProject(keyed.id));
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  await until(() => host.claudeAsked > 0);
  await settled();
  assert.ok(view.root.querySelector(".banner") === null, "the project with a key is not blocked");
  await settled(() => app.switchProject(other.id));
  await until(() => /Claude Code isn't signed in on build-01/.test(view.root.querySelector(".banner")?.textContent ?? ""));
  await settled(() => app.switchProject(keyed.id));
  await until(() => view.root.querySelector(".banner") === null);
});

test("Done after signing in checks the sign-in, and stays with the steps until Claude Code says it is signed in", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.signedIn = false;
  const { app } = await desk(t, host);
  await settled(() => app.signIn());
  const view = await mount(h(App.Provider, { value: app }, h(SignInHelp, {})));
  t.after(() => view.unmount());
  assert.match(view.root.textContent!, /runs claude auth login on build-01/);
  await settled(() => button(view.root, "Done").click());
  await until(() => /isn't signed in on build-01\. Finish the steps in the terminal/.test(view.root.textContent!));
  assert.ok(app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "signinHelp")), "the steps stay open");
  host.signedIn = true;
  await settled(() => button(view.root, "Done").click());
  await until(() => !app.state.layout.groups.some((g) => g.tabs.some((x) => x.kind === "signinHelp" || x.kind === "signin")));
});

test("with no project, the tool window buttons that need one say Open a project first, and Settings and the terminal work", { timeout: 20000 }, async (t) => {
  const { app } = await desk(t);
  const view = await mount(h(App.Provider, { value: app }, h(Stripe, { side: "left" })));
  t.after(() => view.unmount());
  await settled();
  const stripe = (name: string) => [...view.root.querySelectorAll<HTMLElement>(".stripe")].find((b) => b.getAttribute("aria-label")!.startsWith(name))!;
  assert.equal(stripe("Files").getAttribute("aria-disabled"), "true");
  assert.match(stripe("Files").title, /Open a project first/);
  assert.equal(stripe("Settings").getAttribute("aria-disabled"), null);
  assert.equal(stripe("Terminal").getAttribute("aria-disabled"), null);
  // Pressed, it does nothing.
  const before = app.state.panes;
  await settled(() => stripe("Files").click());
  assert.equal(app.state.panes, before);
});

test("the empty editor says what a new session gets in this folder", () => {
  assert.equal(folderKindText(undefined, undefined), "", "nothing while the folder is read");
  assert.equal(folderKindText("nogit", undefined), notGitText);
  assert.match(folderKindText({}, [{ path: "" }] as never), /its own branch and worktree/);
  assert.match(folderKindText("nogit", [{ path: "api" }, { path: "web" }] as never), /^This folder holds 2 repositories\./);
  assert.match(folderKindText("nogit", [{ path: "api" }] as never), /^This folder holds 1 repository\./);
});

test("a project with no sessions says what would stop the first one, with its fix, before New session is pressed", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.signedIn = false;
  const { app } = await desk(t, host);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(EditorArea, {})));
  t.after(() => view.unmount());
  await until(() => /No sessions in orchard/.test(view.root.textContent!));
  await until(() => /Claude Code isn't signed in on build-01/.test(view.root.querySelector(".banner")?.textContent ?? ""));
  assert.ok(button(view.root.querySelector<HTMLElement>(".banner")!, "Sign in"));
  host.signedIn = true;
  await settled(() => button(view.root.querySelector<HTMLElement>(".banner")!, "Check again").click());
  await until(() => view.root.querySelector(".banner") === null);
});

test("a Claude Code too old to run offers Update Claude Code, which types claude update into a new terminal", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.claudeNeeds = "2.1.400";
  const { app } = await desk(t, host);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(EditorArea, {})));
  t.after(() => view.unmount());
  await until(() => /Claude Code 2\.1\.300 is too old on build-01/.test(view.root.querySelector(".banner")?.textContent ?? ""));
  await settled(() => button(view.root.querySelector<HTMLElement>(".banner")!, "Update Claude Code").click());
  await until(() => [...host.terminals.values()].some((x) => x.input === "claude update\r"));
});

test("a project with no sessions offers Resume only when it has an earlier conversation", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const { app } = await desk(t, host);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(EditorArea, {})));
  t.after(() => view.unmount());
  await until(() => host.calls.some((c) => c.method === "sessions.listEarlier"));
  await settled();
  const resume = () => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Resume");
  assert.ok(!resume(), "Resume with nothing to resume");
  assert.match(view.root.textContent!, /Start Claude, or open a file\./);
  assert.match(view.root.textContent!, /F1 lists the keyboard shortcuts\./, "where a new user learns what the keys do");
  host.earlier = [{ conversationId: "c1", title: "Fix the login", updatedAt: "2026-12-01T10:00:00Z" }];
  await settled(() => app.switchProject(p.id));
  view.unmount();
  const again = await mount(h(App.Provider, { value: app }, h(EditorArea, {})));
  t.after(() => again.unmount());
  await until(() => [...again.root.querySelectorAll("button")].some((b) => b.textContent === "Resume"));
  assert.match(again.root.textContent!, /resume an earlier conversation/);
});

test("New session needs only Start: the options are folded and say what is set, and each permission mode says what it does", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.notGit = true;
  const { app } = await desk(t, host);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  await until(() => app.state.status === "nogit");
  await settled();
  const options = view.root.querySelector<HTMLDetailsElement>("details.new-options")!;
  assert.equal(options.open, false);
  assert.match(options.querySelector("summary")!.textContent!, /Options\s*your settings/);
  assert.ok(options.querySelector("select"), "model, mode and effort are inside");
  assert.match(view.root.textContent!, /Optional\. Left empty, Claude starts and waits for you in its terminal\./);
  assert.match(view.root.textContent!, /(Ctrl|Cmd)\+Enter starts the session/, "the key that starts it is said");
  assert.ok(view.root.textContent!.includes(notGitText), "a folder that is not a repository says why there is no worktree");
  for (const m of ["", "default", "acceptEdits", "plan", "auto", "dontAsk"]) assert.ok(modeHint(m), m);
  assert.ok(view.root.textContent!.includes(effortHint), "Effort says what it is");
});

test("on the phone with no project, Sessions says so and its button goes to Start, which offers only the folder to open", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const { app } = await desk(t, new FakeHost(), 390);
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  await until(() => /No project is open on build-01/.test(view.root.textContent!));
  await settled(() => button(view.root, "Open a project").click());
  await until(() => view.root.querySelector('.phone-tabs [aria-current="page"]')?.textContent === "Start");
  await until(() => !!view.root.querySelector(".open-folder"));
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "Start session"), "no session form before a project");
  // Review sends the reader to Start too.
  await settled(() => [...view.root.querySelectorAll<HTMLButtonElement>(".phone-tabs button")].find((b) => b.textContent === "Review")!.click());
  await until(() => /Open one in Start/.test(view.root.textContent!));
  await settled(() => button(view.root, "Open a project").click());
  await until(() => view.root.querySelector('.phone-tabs [aria-current="page"]')?.textContent === "Start");
});

test("New session says what a role is, and a role that can start helpers starts a team in the project folder, as on the phone", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.roles = [{ id: "lead", name: "manager", maySpawn: true, briefing: "Splits the work." }, { id: "worker", name: "worker", maySpawn: false, briefing: "One task." }];
  const { app } = await desk(t, host);
  await settled(() => app.switchProject(p.id));
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  const role = () => {
    const l = [...view.root.querySelectorAll("label")].find((x) => x.textContent === "Role");
    return l && view.root.querySelector<HTMLSelectElement>(`[id="${l.htmlFor}"]`);
  };
  await until(() => (role()?.options.length ?? 0) === 3);
  assert.ok(view.root.textContent!.includes(roleHint));
  assert.equal(view.root.querySelector('[aria-pressed="true"], [aria-checked="true"]')?.textContent, "New worktree");
  await settled(() => {
    role()!.value = "lead";
    role()!.dispatchEvent(new Event("input", { bubbles: true }));
  });
  assert.ok(view.root.textContent!.includes(teamStartHint));
  assert.match(view.root.querySelector('[aria-pressed="true"], [aria-checked="true"]')?.textContent ?? "", /\(shared\)/, "the manager works in the project folder");
});

test("Permission mode starts on your setting, said in one line, with every other mode under More modes", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const { app } = await desk(t, host);
  await settled(() => app.switchProject(p.id));
  await until(() => typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  const select = () => {
    const l = [...view.root.querySelectorAll("label")].find((x) => x.textContent === "Permission mode");
    return l && view.root.querySelector<HTMLSelectElement>(`[id="${l.htmlFor}"]`);
  };
  await until(() => !!view.root.querySelector(".mode-field"));
  assert.ok(!select(), "no list before More modes");
  assert.ok(view.root.textContent!.includes("Your setting (recommended)"));
  assert.ok(view.root.textContent!.includes(modeHint("")!));
  await settled(() => button(view.root, "More modes").click());
  assert.deepEqual([...select()!.options].map((o) => o.value), permissionModes.map((m) => m.value), "every mode is offered");
  assert.equal(select()!.value, "", "your setting stays chosen");
});

test("in a repository with nothing committed, a new session works in the project folder and says why and where to commit, on the desk and the phone", { timeout: 30000 }, async (t) => {
  const { Start } = await import("../src/phone/start/Start.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.head = "";
  const { app } = await desk(t, host);
  await settled(() => app.switchProject(p.id));
  await until(() => typeof app.state.status === "object");
  const deskView = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => deskView.unmount());
  // Each says where its own layout commits.
  await until(() => deskView.root.textContent!.includes(noCommitText("Changes")));
  assert.ok(![...deskView.root.querySelectorAll("button, label")].some((b) => b.textContent === "New worktree"), "no worktree to choose");
  await settled(() => deskView.root.querySelector<HTMLButtonElement>("button[type=submit]")!.click());
  await until(() => host.calls.some((c) => c.method === "sessions.start"));
  assert.equal(host.calls.find((c) => c.method === "sessions.start")!.params.newBranch, undefined, "no branch made from no commit");
  const phone = await mount(h(App.Provider, { value: app }, h(Start, { onStarted: () => {} })));
  t.after(() => phone.unmount());
  await until(() => phone.root.textContent!.includes(noCommitText("Review")));
  assert.ok(!phone.root.textContent!.includes("New worktree"));
  // With a commit, both offer one.
  host.head = "1111111";
  await app.refreshStatus();
  await until(() => phone.root.textContent!.includes("New worktree") && deskView.root.textContent!.includes("New worktree"));
});

test("New session in a folder that is not a repository offers to make it one, and then gives sessions worktrees", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.notGit = true;
  const { app } = await desk(t, host);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  await until(() => app.state.status === "nogit" && view.root.textContent!.includes(notGitText));
  await settled(() => button(view.root, "Create a git repository").click());
  await until(() => host.calls.some((c) => c.method === "vcs.init"));
  await until(() => app.state.status !== "nogit");
  assert.ok(!view.root.textContent!.includes(notGitText), "the note goes once it is one");
});

test("New session says in a line what a team is, beside Start a team instead", { timeout: 20000 }, async (t) => {
  const { teamLine } = await import("../src/sessions/new/NewSession.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const { app } = await desk(t, host);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  await until(() => !!button(view.root, "Start a team instead"));
  assert.ok(view.root.textContent!.includes(teamLine));
  assert.match(teamLine, /helpers, each on a branch of its own/);
});

test("Worktrees says what a worktree is and where one comes from until there is one", { timeout: 20000 }, async (t) => {
  const { Trees, firstWorktreeText } = await import("../src/trees/Trees.tsx");
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId);
  const v = await mount(h(App.Provider, { value: app }, h(Trees, {})));
  t.after(() => v.unmount());
  await until(() => v.root.textContent!.includes("Create worktree"));
  assert.ok(v.root.textContent!.includes(firstWorktreeText));
  // With one, the table shows what a worktree is: the line goes.
  host.worktrees.push({ path: "/work/orchard-wt/next", branch: "next" });
  await settled(() => app.forecast.load(app.state.projectId!));
  await until(() => v.root.textContent!.includes("next"));
  await until(() => !v.root.textContent!.includes(firstWorktreeText));
});
