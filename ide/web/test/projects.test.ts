// Opening a project: the first screen, the Projects tab and the phone's Start.
import { button, mount, settled, until, window, isOff } from "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { App } from "../src/app/ctx.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { FirstOpen, ProjectsTab, shownClosed } from "../src/projects/ProjectsTab.tsx";
import { joinFolder } from "../src/projects/FolderBrowser.tsx";
import { chooseFolderMessage, chooseNativeFolder } from "../src/projects/folders.ts";
import { projectLabel } from "../src/app/text.ts";
import { ProjectPick } from "../src/phone/files/ProjectPick.tsx";
import { desktopPost } from "../src/app/desktop.ts";
import { Start } from "../src/phone/start/Start.tsx";
import { Review } from "../src/phone/review/Review.tsx";
import type { ComponentChildren } from "preact";

async function screen(t: { after(f: () => unknown): void }, view: ComponentChildren, role: "owner" | "watch" = "owner", px = 1440) {
  const host = new FakeHost();
  host.role = role;
  const app = deskController(createClient(host.connect), memoryStorage(), px);
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projects);
  const shown = await mount(h(App.Provider, { value: app }, view));
  t.after(() => shown.unmount());
  return { host, app, root: shown.root };
}

const typeInto = (field: HTMLInputElement, value: string) =>
  settled(() => {
    field.value = value;
    field.dispatchEvent(new InputEvent("input", { bubbles: true }));
  });

test("Open says what to type while the field is empty, and empties it once the folder is open", { timeout: 20000 }, async (t) => {
  const { host, app, root } = await screen(t, h(ProjectsTab, {}));
  const open = button(root, "Open");
  assert.equal(isOff(open), true);
  assert.equal(open.title, "Enter a folder path");
  const field = root.querySelector<HTMLInputElement>("input")!;
  await typeInto(field, "/work/orchard");
  assert.equal(isOff(button(root, "Open")), false);
  await settled(() => button(root, "Open").click());
  await until(() => host.projects.length === 1 && app.state.projectId === host.projects[0]!.id);
  assert.equal(root.querySelector<HTMLInputElement>("input")!.value, "");
});

test("the first screen's Use Flockdeck from your phone opens Remote and account while remote access is off, and Devices once it is on", { timeout: 20000 }, async (t) => {
  const { host, app, root } = await screen(t, h(FirstOpen, {}));
  host.remote = { ...host.remote, enabled: false, connected: false };
  await settled(() => button(root, "Use Flockdeck from your phone").click());
  await until(() => app.state.settingsPage === "remote");
  app.store.set({ settingsPage: undefined });
  host.remote = { ...host.remote, enabled: true, connected: true };
  await settled(() => button(root, "Use Flockdeck from your phone").click());
  await until(() => app.state.settingsPage === "devices");
});

test("the first screen, after the last project is closed, offers it again under Recently closed", { timeout: 20000 }, async (t) => {
  const { host, app, root } = await screen(t, h(FirstOpen, {}));
  assert.match(root.textContent!, /Choose the folder, or type its path, such as ~\/code\/app\./);
  assert.match(root.textContent!, /Connect to another machine: opens app\.flockdeck\.ai in your browser\./);
  host.addProject("orchard", "/work/orchard");
  await settled(() => app.openProject("/work/orchard"));
  await app.closeProject(host.projects[0]!.id);
  await until(() => root.querySelector(".recently-closed td")?.textContent === "orchard");
  await settled(() => button(root, "Reopen").click());
  await until(() => host.projects.some((x) => x.name === "orchard"));
});

test("the first screen says what blocks sessions, Claude Code missing or signed out, with the next step, and asks once", { timeout: 20000 }, async (t) => {
  const banner = (root: HTMLElement) => root.querySelector(".banner")?.textContent ?? "";
  for (const [installed, signedIn, said] of [
    [true, true, ""],
    [true, false, "Claude Code isn't signed in on build-01"],
    [false, undefined, "Claude Code isn't installed on build-01"],
  ] as const) {
    const host = new FakeHost();
    host.claudeInstalled = installed;
    host.signedIn = signedIn;
    const app = deskController(createClient(host.connect), memoryStorage(), 1440);
    t.after(() => app.dispose());
    await until(() => app.state.conn.status === "connected" && !!app.state.projects);
    const first = await mount(h(App.Provider, { value: app }, h(FirstOpen, {})));
    t.after(() => first.unmount());
    await until(() => host.claudeAsked === 1);
    await settled();
    // The banner's code loads the first time something blocks sessions.
    if (said) await until(() => banner(first.root).startsWith(said));
    assert.equal(banner(first.root).startsWith(said), true, banner(first.root));
    if (!said) assert.ok(first.root.querySelector(".banner") === null);
    // Missing: where to install it, and no sign-in that would fail. Signed out: Sign in.
    const signIn = [...first.root.querySelectorAll(".banner button")].some((b) => b.textContent === "Sign in");
    assert.equal(signIn, installed && signedIn === false);
    assert.ok(!!first.root.querySelector('.banner a[href="https://code.claude.com/docs/en/setup"]') === !installed);
    if (said) {
      // Check again asks anew: fixed on the machine, the banner goes.
      host.claudeInstalled = true;
      host.signedIn = true;
      await settled(() => button(first.root, "Check again").click());
      await until(() => first.root.querySelector(".banner") === null);
      assert.equal(host.claudeAsked, 2);
    }
  }
});

test("the first screen has one primary action: Choose folder... until a path is typed, then Open", { timeout: 20000 }, async (t) => {
  const { root } = await screen(t, h(FirstOpen, {}));
  const primary = () => [...root.querySelectorAll(".open-folder .btn-primary")].map((b) => b.textContent);
  assert.deepEqual(primary(), ["Choose folder..."]);
  await typeInto(root.querySelector<HTMLInputElement>(".open-folder input")!, "~/code/app");
  assert.deepEqual(primary(), ["Open"]);
  assert.match(root.textContent!, /A project is a folder of code on build-01/);
});

test("Choose folder... walks the host's folders from home and puts the one chosen in the field", { timeout: 20000 }, async (t) => {
  const { host, app, root } = await screen(t, h(ProjectsTab, {}));
  await settled(() => button(root, "Choose folder...").click());
  const list = () => [...root.querySelectorAll(".folder-list button")].map((b) => b.textContent);
  await until(() => list().join() === "..,code,notes");
  assert.match(root.querySelector(".folder-at")!.textContent!, /\/home\/me/);
  await settled(() => button(root, "code").click());
  await until(() => list().join() === "..,app");
  await settled(() => button(root, "..").click());
  await until(() => list().join() === "..,code,notes");
  await settled(() => button(root, "code").click());
  await until(() => list().join() === "..,app");
  await settled(() => button(root, "Choose this folder").click());
  assert.ok(root.querySelector(".folder-list") === null);
  assert.equal(root.querySelector<HTMLInputElement>(".open-folder input")!.value, "/home/me/code");
  host.folders["/home/me/code"] = ["app"];
  await settled(() => button(root, "Open").click());
  await until(() => app.state.projectId !== undefined && host.projects.some((x) => x.root === "/home/me/code"));
});

test("the desktop window's bridge posts the ask and reads the answer, and the host's folders join with its separator", async () => {
  const posted: string[] = [];
  const bridge = { chrome: { webview: { postMessage: (m: string) => posted.push(m) } } };
  assert.equal(desktopPost({ ...bridge, location: { search: "" } }), undefined, "a browser tab is not the desktop window");
  const post = desktopPost({ ...bridge, location: { search: "?window=app" } })!;
  const target = document.createElement("span");
  const chosen = chooseNativeFolder(post, target);
  assert.deepEqual(posted, [chooseFolderMessage]);
  target.dispatchEvent(new CustomEvent("flockdeck:folder", { detail: { path: "C:\\Users\\jim\\code" } }));
  assert.deepEqual(await chosen, { path: "C:\\Users\\jim\\code" });
  const mac = desktopPost({ webkit: { messageHandlers: { external: { postMessage: (m: string) => posted.push(m) } } }, location: { search: "?window=app" } });
  assert.ok(mac, "the macOS and Linux bridge");
  // The host's folders join with the host's separator.
  assert.equal(joinFolder("C:\\Users", "jim"), "C:\\Users\\jim");
  assert.equal(joinFolder("C:\\", "Users"), "C:\\Users");
  assert.equal(joinFolder("/", "home"), "/home");
  assert.equal(joinFolder("/home", "me"), "/home/me");
});

test("in the desktop window, Choose folder puts the dialog's folder in the field, or shows the host's folders when the dialog cannot open", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/?window=app");
  t.after(() => window.happyDOM.setURL("http://localhost/"));
  let answer: { path?: string; error?: string } = { path: "/home/me/notes" };
  const g = globalThis as { chrome?: unknown };
  g.chrome = { webview: { postMessage: () => queueMicrotask(() => window.dispatchEvent(new window.CustomEvent("flockdeck:folder", { detail: answer }))) } };
  t.after(() => delete g.chrome);
  const { root } = await screen(t, h(ProjectsTab, {}));
  await settled(() => button(root, "Choose folder...").click());
  await settled();
  assert.equal(root.querySelector<HTMLInputElement>(".open-folder input")!.value, "/home/me/notes");
  assert.ok(root.querySelector(".folder-list") === null, "the host's folders are not shown as well");
  answer = { error: "no dialog here" };
  await settled(() => button(root, "Choose folder...").click());
  await until(() => !!root.querySelector(".folder-list button"));
});

test("a watching device's first screen says no project is open and offers no folder field", { timeout: 20000 }, async (t) => {
  const { root } = await screen(t, h(FirstOpen, {}), "watch");
  assert.match(root.textContent!, /No project is open on/);
  assert.match(root.textContent!, /make it an Owner/);
  assert.ok(root.querySelector("input") === null);
});

test("the phone's Start opens a folder when the machine has no project, and then offers the form", { timeout: 20000 }, async (t) => {
  const { host, root } = await screen(t, h(Start, { onStarted: () => undefined }), "owner", 320);
  assert.match(root.textContent!, /No project is open on/);
  await typeInto(root.querySelector<HTMLInputElement>(".open-folder input")!, "/work/orchard");
  await settled(() => button(root, "Open").click());
  await until(() => host.projects.length === 1 && root.querySelector(".open-folder") === null);
  assert.match(root.textContent!, /First message/);
});

test("with no project, the phone's Review points an owner to Start and tells a watcher only that none is open", { timeout: 20000 }, async (t) => {
  const owner = await screen(t, h(Review, { onOpen: () => undefined }), "owner", 320);
  assert.match(owner.root.textContent!, /No project is open\. Open one in Start to see its files and changes here\./);
  const watcher = await screen(t, h(Review, { onOpen: () => undefined }), "watch", 320);
  assert.match(watcher.root.textContent!, /No project is open\./);
  assert.doesNotMatch(watcher.root.textContent!, /Start/);
});

test("a closed project is listed under Recently closed, newest first and at most ten, and Reopen or the notice's Undo brings it back", { timeout: 20000 }, async (t) => {
  const { host, app, root } = await screen(t, h(ProjectsTab, {}));
  for (let i = 0; i < 12; i++) host.addProject(`p${i}`, `/work/p${i}`);
  // Opening one that is already open reads the list again.
  await settled(() => app.openProject("/work/p0"));
  for (const x of host.projects.slice(0, 11)) await app.closeProject(x.id);
  await until(() => root.querySelector(".recently-closed td")?.textContent === "p10");
  assert.equal(root.querySelectorAll(".recently-closed tr").length, shownClosed);

  // The notice of the last close undoes it.
  const toast = app.state.toast!;
  assert.equal(toast.text, "Closed p10.");
  await settled(() => toast.action!.run());
  await until(() => host.projects.some((x) => x.name === "p10"));
  await until(() => root.querySelector(".recently-closed td")!.textContent === "p9");

  const reopen = button(root, "Reopen");
  assert.equal(reopen.getAttribute("aria-label"), "Reopen p9");
  reopen.focus();
  await settled(() => reopen.click());
  await until(() => host.projects.some((x) => x.name === "p9"));
  // Its row goes, and the focus goes to the control nearest it, not the page.
  await until(() => !reopen.isConnected);
  await until(() => document.activeElement !== document.body && root.contains(document.activeElement));
});

test("a project renamed is shown by its new name and the dialog closes, even when the list cannot be read again just then", { timeout: 20000 }, async (t) => {
  const { Dialogs } = await import("../src/app/Overlays.tsx");
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.projects?.length === 1);
  const view = await mount(h(App.Provider, { value: app }, [h(ProjectsTab, {}), h(Dialogs, {})]));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Rename...").click());
  const field = view.root.querySelector<HTMLInputElement>(".dialog input")!;
  await typeInto(field, "grove");
  host.failing.add("projects.list");
  await settled(() => button(view.root, "Rename").click());
  await until(() => !view.root.querySelector(".dialog"));
  assert.equal(app.state.projects![0]!.name, "grove");
  assert.ok(view.root.textContent!.includes("grove"));
});

test("two projects of one name are told apart by the folder each is in, and a name of its own stays as it is", () => {
  const a = { name: "web", root: "/work/shop/web" };
  const b = { name: "web", root: "C:\\work\\blog\\web\\" };
  const c = { name: "api", root: "/work/shop/api" };
  const all = [a, b, c];
  assert.equal(projectLabel(a, all), "web (in shop)");
  assert.equal(projectLabel(b, all), "web (in blog)");
  assert.equal(projectLabel(c, all), "api");
});

test("the phone's project picker tells two projects of one name apart", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("web", "/work/shop/web");
  host.addProject("web", "/work/blog/web");
  const app = deskController(createClient(host.connect), memoryStorage(), 390);
  t.after(() => app.dispose());
  await until(() => app.state.projects?.length === 2);
  const view = await mount(h(App.Provider, { value: app }, h(ProjectPick, {})));
  t.after(() => view.unmount());
  const options = [...view.root.querySelectorAll("option")].map((o) => o.textContent);
  assert.deepEqual(options, ["web (in shop)", "web (in blog)"]);
});
