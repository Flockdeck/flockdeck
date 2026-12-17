// Components in a browser DOM (happy-dom): what needs effects, events and
// re-renders to show.
import "./dom.ts";
import { test, mock } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { App } from "../src/app/ctx.ts";
import { refusedLongText } from "../src/devices/model.ts";
import { Toast } from "../src/app/Overlays.tsx";
import { EditorArea } from "../src/app/EditorArea.tsx";
import { PhoneShell } from "../src/phone/app/PhoneShell.tsx";
import { RemoteContext } from "../src/devices/Remote.tsx";
import { addDesktopText, incompleteLinkText, pairedAlreadyText, EmailPairingView, incomingLinks, landingText, passkeyText, PairingView, RemoteRoot, scanToPairText, lostPairingText, verifyThereText } from "../src/pair/RemoteRoot.tsx";
import type { EmailPairing } from "../src/pair/emailpair.ts";
import { createVault, indexedKeyValue } from "../src/net/remote/vault.ts";
import { HomeScreenHint, homeScreenText } from "../src/phone/pair/hint.tsx";
import type { PushPlace } from "../src/notify/push.ts";
import type { Pairing } from "../src/pair/pairing.ts";
import type { Remote } from "../src/net/remote/connect.ts";
import { RelayError } from "../src/net/remote/relay.ts";
import type { Machine } from "../src/net/remote/vault.ts";
import type { Trouble } from "../src/net/remote/connect.ts";
import { tapMessage } from "../src/phone/app/pushTap.ts";
import { Connecting } from "../src/phone/app/Offline.tsx";
import { Disconnected } from "../src/app/Disconnected.tsx";
import { said } from "../src/app/spoken.ts";
import { UsageButton } from "../src/usage/Usage.tsx";
import { Dialog, Tab as TabControl } from "../src/controls/index.ts";
import { useMenu } from "../src/app/bits.tsx";
import { useState } from "preact/hooks";
import type { Tab } from "../src/app/layout.ts";
import { DiffTab } from "../src/changes/DiffTab.tsx";
import { NewSession } from "../src/sessions/new/NewSession.tsx";
import { SessionsTool } from "../src/sessions/Sessions.tsx";
import { Start } from "../src/phone/start/Start.tsx";
import { Review } from "../src/phone/review/Review.tsx";
import { Adaptive } from "../src/phone/app/Adaptive.tsx";
import { PushDevices, pushNeedsText } from "../src/notify/PushDevices.tsx";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { act } from "preact/test-utils";
import { button, isOff, mount, settled, until, window } from "./dom.ts";

/** Waits, letting renders and effects run, until ok() holds. */
test("a notice held when it went does not hold the next one", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "waiting", waitingFor: "permission", tool: "Bash" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const view = await mount(h(App.Provider, { value: app }, h(Toast, { onOpen: undefined })));
  t.after(() => view.unmount());
  await settled(() => app.store.set({ toast: { title: "Moves is waiting", text: "Bash", sessionId: s.id } }));
  // The pointer is on the notice when Open is pressed. Opening the session
  // takes the notice away, and a removed element fires no pointerleave.
  await settled(() => view.root.querySelector(".toast")!.dispatchEvent(new PointerEvent("pointerenter")));
  await settled(() => button(view.root, "Open").click());
  assert.equal(app.activeTab()?.kind, "session");
  assert.equal(app.state.toast, undefined);
  mock.timers.enable({ apis: ["setTimeout"] });
  try {
    // Flushed at once: a settle would wait on a timer that is mocked.
    act(() => app.store.set({ toast: { title: "Tests finished", text: "" } }));
    mock.timers.tick(8000);
    assert.equal(app.state.toast, undefined, "the next notice timed out");
  } finally {
    mock.timers.reset();
  }
});

test("Open file on a diff opens the file in the diff's checkout, not the one now open", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard", { "a.txt": "new\n" });
  host.diffs.set("a.txt", "@@ -1 +1 @@\n-old\n+new\n");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  // The diff is of a worktree; the window has since gone back to the main checkout.
  const tab = { kind: "diff" as const, path: "a.txt", checkout: "/work/orchard-fix" };
  app.store.set({ checkout: "" });
  const view = await mount(h(App.Provider, { value: app }, h(DiffTab, { tab })));
  t.after(() => view.unmount());
  await settled();
  await settled(() => button(view.root, "Open file").click());
  const open = app.activeTab();
  assert.equal(open?.kind, "file");
  assert.equal(open?.kind === "file" && open.checkout, "/work/orchard-fix");
});

test("the new-session form opened while away reads its roles and branches on reconnect", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  host.down = true;
  host.disconnect();
  await until(() => app.state.conn.status !== "connected");
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  const roles = () => [...view.root.querySelectorAll("option")].map((o) => o.textContent);
  assert.ok(roles().includes("No role") && !roles().includes("worker"));
  host.down = false;
  await until(() => app.state.conn.status === "connected");
  await settled();
  assert.ok(roles().includes("worker"), `roles after reconnect: ${roles().join(", ")}`);
});

test("a new session in a new worktree can start at once, on the first free session-n branch", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  host.branches = ["main", "session-1"];
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId && typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  const field = () => {
    const label = [...view.root.querySelectorAll("label")].find((l) => l.textContent === "Branch");
    return label && view.root.querySelector<HTMLInputElement>(`[id="${label.htmlFor}"]`);
  };
  await until(() => field()?.value === "session-2");
  assert.ok(!isOff(button(view.root, "Start session")), "Start session needs no typing");
  await settled(() => {
    field()!.value = "fix-login";
    field()!.dispatchEvent(new InputEvent("input", { bubbles: true }));
  });
  await settled(() => button(view.root, "Start session").click());
  await until(() => host.branches.includes("fix-login"));
});

test("Earlier does not show the last project's conversations while the new one's are read", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const a = host.addProject("orchard", "/work/orchard");
  const b = host.addProject("quince", "/work/quince");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.switchProject(a.id);
  // Each project's list, the second held until released.
  let release = () => {};
  const call = app.transport.call.bind(app.transport);
  app.transport.call = (async (method: string, params: { projectId?: string }) => {
    if (method !== "sessions.listEarlier") return call(method as never, params as never);
    const title = params.projectId === a.id ? "Planting the orchard" : "Pruning the quince";
    if (params.projectId === b.id) await new Promise<void>((r) => (release = r));
    return { conversations: [{ conversationId: "c-" + title, title, updatedAt: "2026-12-01T10:00:00Z" }] };
  }) as typeof app.transport.call;
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Earlier").click());
  await until(() => view.root.textContent!.includes("Planting the orchard"));
  await settled(() => app.switchProject(b.id));
  assert.equal(app.state.projectId, b.id);
  assert.doesNotMatch(view.root.textContent!, /Planting the orchard/);
  await settled(() => release());
  assert.match(view.root.textContent!, /Pruning the quince/);
});

test("sessions of a closed project are listed under Other projects, named by the host, and the project opens again", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const keep = host.addProject("orchard", "/work/orchard");
  const gone = host.addProject("quince", "/work/quince");
  const forgotten = host.addProject("pear", "/work/pear");
  host.addSession(keep.id, "Moves");
  host.addSession(gone.id, "Left running", { checkout: "/work/quince-fix" });
  host.addSession(forgotten.id, "Still pruning");
  // A project the host no longer keeps, open or closed.
  host.projects = host.projects.filter((p) => p !== forgotten);
  // Closed on another device, before this window ever listed it.
  const other = createClient(host.connect);
  await settled();
  await other.call("projects.close", { id: gone.id });
  other.close();
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.projects && !!app.state.sessions);
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Reopen project"));
  const text = view.root.textContent!;
  assert.match(text, /Other projects/);
  assert.match(text, /Left running/);
  // The project's own name, not the session's worktree.
  assert.equal(view.root.querySelector(".session-other-head .list-line")?.textContent, "quince");
  // One the host no longer knows is opened again from Projects, as the rest of the window names it.
  const pear = [...view.root.querySelectorAll(".session-other-head")].find((r) => r.textContent!.startsWith("pear"))!;
  assert.equal(pear.querySelector("button")!.title, "Open it again from Projects");
  await settled(() => button(view.root, "Reopen project").click());
  await until(() => !!app.state.projects?.some((p) => p.id === gone.id));
  await settled();
  assert.deepEqual([...view.root.querySelectorAll(".session-other-head .list-line")].map((l) => l.textContent), ["pear"]);
});

test("a group that holds others' tabs at medium width says how many groups it merges", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const one = (tab: Tab) => ({ tabs: [tab], active: 0 });
  // Three groups, from a wide window.
  app.store.set({
    layout: { groups: [one({ kind: "settings" }), one({ kind: "log" }), one({ kind: "signinHelp" })], focused: 0, ratios: [1, 1, 1] },
    width: "medium",
  });
  const view = await mount(h(App.Provider, { value: app }, h(EditorArea, {})));
  t.after(() => view.unmount());
  await settled();
  const notes = () => [...view.root.querySelectorAll(".tabs-note")].map((n) => n.textContent);
  assert.equal(view.root.querySelectorAll("section.group").length, 2);
  assert.deepEqual(notes(), ["2 groups merged"]);
  // With room for all of them, or none side by side, nothing is said.
  await settled(() => app.store.set({ width: "wide" }));
  assert.deepEqual(notes(), []);
  await settled(() => app.store.set({ width: "narrow" }));
  assert.deepEqual(notes(), []);
});

test("the phone starts a session with the model, mode and effort chosen under Options", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  app.store.set({ projects: host.projects, projectId: p.id });
  let started = "";
  const view = await mount(h(App.Provider, { value: app }, h(Start, { onStarted: (id: string) => (started = id) })));
  t.after(() => view.unmount());
  const options = view.root.querySelector("details.phone-options") as HTMLDetailsElement;
  assert.ok(options && !options.open, "the options start closed");
  assert.match(options.querySelector("summary")!.textContent!, /your settings/);
  const choose = (label: string, value: string) => {
    const l = [...view.root.querySelectorAll("label")].find((x) => x.textContent?.trim() === label);
    const select = document.getElementById(l!.htmlFor) as HTMLSelectElement;
    assert.ok([...select.options].some((o) => o.value === value), `${label} offers ${value}`);
    select.value = value;
    select.dispatchEvent(new Event("input", { bubbles: true }));
  };
  // The branch is named from the first message.
  await settled(() => {
    const text = view.root.querySelector("textarea")!;
    text.value = "Add a retry button";
    text.dispatchEvent(new Event("input", { bubbles: true }));
  });
  await settled(() => button(view.root, "More modes").click());
  await settled(() => {
    choose("Model", "opus");
    choose("Permission mode", "auto");
    choose("Effort", "high");
  });
  assert.match(options.querySelector("summary")!.textContent!, /opus, auto, high effort/);
  await settled(() => button(view.root, "Start session").click());
  await until(() => started !== "");
  const call = host.calls.find((c) => c.method === "sessions.start");
  assert.deepEqual([call?.params.model, call?.params.permissionMode, call?.params.effort], ["opus", "auto", "high"]);
});

test("a tab of a merged group has the tab menu, and Close others closes the rest of what is drawn", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const one = (tab: Tab) => ({ tabs: [tab], active: 0 });
  app.store.set({
    layout: { groups: [one({ kind: "settings" }), one({ kind: "log" }), one({ kind: "signinHelp" })], focused: 0, ratios: [1, 1, 1] },
    width: "medium",
  });
  const view = await mount(h(App.Provider, { value: app }, h(EditorArea, {})));
  t.after(() => view.unmount());
  await settled();
  const merged = view.root.querySelectorAll("section.group")[1]!;
  const log = [...merged.querySelectorAll(".tab-wrap")].find((w) => w.textContent!.includes("Flockdeck log"))!;
  await settled(() => log.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  const item = (label: string) => [...view.root.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')].find((b) => b.textContent!.startsWith(label));
  assert.ok(item("Close others"), "the menu opened");
  assert.equal(item("Close others")!.disabled, false);
  await settled(() => item("Close others")!.click());
  // The other merged tab is closed; the group beside it is not part of the strip.
  const kinds = app.state.layout.groups.flatMap((g) => g.tabs.map((x) => x.kind));
  assert.deepEqual(kinds.sort(), ["log", "settings"]);
});

// Three groups drawn as two: the splitter moved the first group against the
// second alone, so it stopped early, and in a narrower area not at all.
test("the splitter beside a merged group moves against the whole merged group", async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await settled();
  const one = (tab: Tab) => ({ tabs: [tab], active: 0 });
  const three = { groups: [one({ kind: "settings" }), one({ kind: "log" }), one({ kind: "signinHelp" })], focused: 0, ratios: [1, 1, 1] };
  app.store.set({ layout: three, width: "medium" });
  const view = await mount(h(App.Provider, { value: app }, h(EditorArea, {})));
  t.after(() => view.unmount());
  await settled();
  const area = view.root.querySelector<HTMLElement>("main.groups")!;
  let width = 1300;
  Object.defineProperty(area, "clientWidth", { get: () => width, configurable: true });
  const splitter = view.root.querySelector<HTMLElement>('[role="separator"][aria-label="Editor group width"]')!;
  const press = async (n: number) => {
    for (let i = 0; i < n; i++) await settled(() => splitter.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", bubbles: true })));
  };
  const share = () => {
    const r = app.state.layout.ratios;
    return (r[0]! / r.reduce((a, b) => a + b, 0)) * width;
  };

  // 160px to the right: the merged group has 867px, so it can give that.
  await press(10);
  assert.ok(Math.abs(share() - (1300 / 3 + 160)) < 1, `the first group is ${share()}px`);
  const [, a, b] = app.state.layout.ratios;
  assert.ok(Math.abs(a! - b!) < 1e-9, "the change was not spread over the merged groups");
  assert.match(splitter.getAttribute("aria-valuenow")!, /^4[56]$/);

  // Room for two groups of 360px but not three: it still moves, here up to
  // the 360px a group keeps.
  app.store.set({ layout: three });
  await settled();
  width = 1000;
  await press(1);
  assert.ok(Math.abs(share() - 360) < 1, `in a narrower area the first group is ${share()}px`);
});

// The phone's push-tap: a fake service worker carries the tap message.
function fakeServiceWorker(): EventTarget {
  const sw = new (window as unknown as { EventTarget: typeof EventTarget }).EventTarget();
  Object.defineProperty(navigator, "serviceWorker", { value: sw, configurable: true });
  return sw;
}

test("a push tap opens the one waiting session once the sessions load, and only once", { timeout: 20000 }, async (t) => {
  fakeServiceWorker();
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Moves", { state: "working" });
  const s = host.addSession(p.id, "Prunes", { state: "waiting", waitingFor: "permission", tool: "Bash" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  // Drawn before the sessions are known. Adaptive takes ?from=push out of the
  // address and passes it on (tested with the desk below).
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: true })));
  t.after(() => view.unmount());
  const title = () => view.root.querySelector("h1")?.textContent;
  await until(() => title() === "Prunes");
  // Back on the list, a later change to the sessions does not open it again.
  await settled(() => button(view.root, "‹ Back").click());
  await settled(() => host.setSession(s.id, { tool: "Edit" }));
  await settled();
  assert.notEqual(title(), "Prunes");
});

test("a phone that cannot reach its machine can go back to its machines, and is offered to forget one that turns it away only after two minutes", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect, { backoff: [600] }), memoryStorage(), 400);
  t.after(() => (app.dispose(), app.transport.close()));
  const did: string[] = [];
  const remote = (trouble: Trouble) => ({ machineId: "m1", leave: () => did.push("leave"), forget: () => did.push("forget"), trouble });
  const shell = (trouble: Trouble) => h(App.Provider, { value: app }, h(RemoteContext.Provider, { value: remote(trouble) }, h(PhoneShell, { fromPush: false, bandAfter: 0 })));
  const away = await mount(shell("unreachable"));
  await until(() => app.state.conn.status === "connected");
  host.down = true;
  host.disconnect();
  await until(() => !!away.root.querySelector(".phone-lost"));
  const named = (root: HTMLElement, label: string) => [...root.querySelectorAll("button")].find((b) => b.textContent === label);
  assert.ok(!named(away.root, "Forget this machine"), "a machine that is only away is not offered to forget");
  await settled(() => named(away.root, "Choose another machine")!.click());
  await away.unmount();
  const forgets = (root: HTMLElement) => [...root.querySelectorAll("button")].filter((b) => b.textContent!.startsWith("Forget"));
  const refused = await mount(shell("refused"));
  t.after(() => refused.unmount());
  await until(() => !!refused.root.querySelector(".phone-lost"));
  assert.match(refused.root.querySelector(".phone-lost")!.textContent!, / isn't available right now\. Still trying\./);
  assert.deepEqual(forgets(refused.root), [], "not offered to forget in the first two minutes");
  await refused.unmount();
  const long = await mount(shell("refused_long"));
  t.after(() => long.unmount());
  await until(() => !!long.root.querySelector(".phone-lost"));
  // Past two minutes it says what to do about the likely causes, and offers Forget.
  assert.ok(long.root.querySelector(".phone-lost")!.textContent!.includes(`isn't available right now. ${refusedLongText(app.machine)} Still trying.`));
  const [forget] = forgets(long.root);
  assert.equal(forget?.textContent, `Forget ${app.machine}`);
  assert.ok(forget!.classList.contains("btn-link"), "as a quiet link");
  await settled(() => forget!.click());
  assert.deepEqual(did, ["leave", "forget"]);
  await long.unmount();
  // A lapsed account: Try again cannot help, so none is offered; the client keeps trying by itself.
  const lapsed = await mount(shell("lapsed"));
  t.after(() => lapsed.unmount());
  await until(() => !!lapsed.root.querySelector(".phone-lost"));
  assert.match(lapsed.root.textContent!, /connects by itself once you have/);
  assert.ok(!named(lapsed.root, "Try again"), "Try again is not offered for a lapsed account");
  assert.ok(named(lapsed.root, "Choose another machine"));
});

test("the phone asks for the new address when its token is refused, as the desk does, and connects with it", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  host.refuseToken = true;
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  await until(() => app.state.conn.status === "unauthorized");
  await until(() => !!view.root.querySelector("form.phone-page input"));
  assert.match(view.root.textContent!, /access token no longer works/);
  assert.ok(![...view.root.querySelectorAll("button")].some((b) => b.textContent === "Reload"), "Reload cannot bring a new token");
  const field = view.root.querySelector<HTMLInputElement>("form.phone-page input")!;
  const type = (v: string) =>
    settled(() => {
      field.value = v;
      field.dispatchEvent(new InputEvent("input", { bubbles: true }));
    });
  await type("not an address");
  await settled(() => button(view.root, "Connect").click());
  assert.match(view.root.textContent!, /Paste the full address, starting http:\/\/localhost\//);
  host.refuseToken = false;
  await type("http://localhost/#token=fresh");
  await settled(() => button(view.root, "Connect").click());
  await until(() => app.state.conn.status === "connected");
});

test("a tap that opens the remote page goes to its machine, or the only one, and with more and none named says one needs you", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/");
  const machine = (id: string, name: string) => ({ id, name, token: id }) as unknown as Machine;
  const dialled: unknown[] = [];
  // A dial that never gets through: the window stays on its connecting screen.
  const remote = (machines: Machine[]) =>
    ({
      secure: { backoff: () => ({ delay: () => 600_000, ended: () => {} }) },
      vault: { machines: async () => machines, pending: async () => [], open: (token: unknown) => (dialled.push(token), Promise.reject(new Error("locked"))) },
      tunnels: () => Promise.reject(new Error("offline")),
    }) as unknown as Remote;
  const heading = (root: HTMLElement) => root.querySelector("h1")?.textContent ?? "";
  const one = await mount(h(RemoteRoot, { remote: remote([machine("a", "jim-pc")]), incoming: incomingLinks(undefined), tap: {} }));
  t.after(() => one.unmount());
  // The machine's screen, once its first dial has failed.
  await until(() => [...one.root.querySelectorAll("button")].some((b) => b.textContent === "Back"));
  assert.equal(heading(one.root), "Cannot reach jim-pc", "the machine is named, as the phone names it");
  await settled(() => button(one.root, "Back").click());
  assert.equal(heading(one.root), "Flockdeck", "Back shows the list, and does not open the machine again");
  // With no machine paired, the page says where the code to scan is.
  const none = await mount(h(RemoteRoot, { remote: remote([]), incoming: incomingLinks(undefined), tap: {} }));
  t.after(() => none.unmount());
  await until(() => none.root.textContent!.includes(scanToPairText));
  assert.match(scanToPairText, /scan the code shown in Flockdeck on your desktop, under Settings > Devices/);
  const two = await mount(h(RemoteRoot, { remote: remote([machine("a", "jim-pc"), machine("b", "studio")]), incoming: incomingLinks(undefined), tap: {} }));
  t.after(() => two.unmount());
  await until(() => !!two.root.textContent?.includes("One of these desktops needs you"));
  assert.equal(heading(two.root), "Flockdeck");
  // A tap from a worker that knows its machine opens that one.
  const named = await mount(h(RemoteRoot, { remote: remote([machine("a", "jim-pc"), machine("b", "studio")]), incoming: incomingLinks(undefined), tap: { machine: "b" } }));
  t.after(() => named.unmount());
  await until(() => dialled.includes("b"));
});

test("a tap for a desktop this browser no longer holds opens no other one and says the pairing is gone", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/");
  const dialled: unknown[] = [];
  const remote = (machines: Machine[]) =>
    ({
      secure: { backoff: () => ({ delay: () => 600_000, ended: () => {} }) },
      vault: { machines: async () => machines, pending: async () => [], open: (token: unknown) => (dialled.push(token), Promise.reject(new Error("locked"))) },
      tunnels: () => Promise.reject(new Error("offline")),
    }) as unknown as Remote;
  // Storage cleared, then paired again with another desktop: the tap is for b,
  // and a is the only one held.
  const other = await mount(h(RemoteRoot, { remote: remote([{ id: "a", name: "jim-pc", token: "a" } as unknown as Machine]), incoming: incomingLinks(undefined), tap: { machine: "b" } }));
  t.after(() => other.unmount());
  await until(() => other.root.textContent!.includes(lostPairingText));
  assert.deepEqual(dialled, [], "the desktop that sent nothing is not opened");
  // Storage cleared and nothing paired since.
  const none = await mount(h(RemoteRoot, { remote: remote([]), incoming: incomingLinks(undefined), tap: { machine: "b" } }));
  t.after(() => none.unmount());
  await until(() => none.root.textContent!.includes(lostPairingText));
  assert.ok(none.root.textContent!.includes(scanToPairText));
});

test("on the remote page the system's back returns from a machine to the list instead of leaving the page", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/");
  const remote = {
    secure: { backoff: () => ({ delay: () => 600_000, ended: () => {} }) },
    vault: { machines: async () => [{ id: "a", name: "jim-pc", token: "a" }], pending: async () => [], open: () => Promise.reject(new Error("locked")) },
    tunnels: () => Promise.reject(new Error("offline")),
  } as unknown as Remote;
  const view = await mount(h(RemoteRoot, { remote, incoming: incomingLinks(undefined), tap: {} }));
  t.after(() => view.unmount());
  await until(() => view.root.querySelector("h1")?.textContent === "Cannot reach jim-pc");
  const depth = window.history.length;
  await settled(() => window.history.back());
  await until(() => view.root.querySelector("h1")?.textContent === "Flockdeck");
  assert.ok(window.history.length >= depth, "the page was not left");
});

test("a link for a desktop this device already paired with says so, and opens it, while Pair stays for one turned away", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/");
  // The link's fingerprint is 48 zero bytes, which is the paired desktop's id.
  const id = "A".repeat(64);
  const fragment = `#1.${"A".repeat(22)}.${"A".repeat(22)}.${id}`;
  const remote = (machines: { id: string; name: string; token: string }[]) =>
    ({
      secure: { backoff: () => ({ delay: () => 600_000, ended: () => {} }) },
      vault: { machines: async () => machines, machine: async (x: string) => machines.find((m) => m.id === x), pending: async () => [], open: () => Promise.reject(new Error("locked")) },
      tunnels: () => Promise.reject(new Error("offline")),
    }) as unknown as Remote;
  const other = await mount(h(RemoteRoot, { remote: remote([{ id: "b", name: "studio", token: "b" }]), incoming: incomingLinks(fragment) }));
  t.after(() => other.unmount());
  await until(() => other.root.querySelector("h1")?.textContent === "Pair this device");
  await settled();
  assert.ok(!other.root.textContent!.includes("already paired"), "a desktop not paired here says nothing of it");

  const view = await mount(h(RemoteRoot, { remote: remote([{ id, name: "jim-pc", token: "a" }]), incoming: incomingLinks(fragment) }));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes(pairedAlreadyText("jim-pc")));
  assert.ok(button(view.root, "Pair"), "pairing again stays, for a desktop that turned this device away");
  await settled(() => button(view.root, "Open jim-pc").click());
  await until(() => view.root.querySelector("h1")?.textContent === "Cannot reach jim-pc");
});

test("a machine that turns this device away keeps its headline while tried, and offers Forget beside it after two minutes", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/");
  const remote = {
    secure: { backoff: () => ({ delay: () => 600_000, ended: () => {} }) },
    vault: { machines: async () => [{ id: "a", name: "jim-pc", token: "a" }], pending: async () => [], open: async () => new Uint8Array() },
    tunnels: () => Promise.reject(new RelayError(4001)),
  } as unknown as Remote;
  const view = await mount(h(RemoteRoot, { remote, incoming: incomingLinks(undefined), tap: {} }));
  t.after(() => view.unmount());
  const has = (label: string) => [...view.root.querySelectorAll("button")].some((b) => b.textContent === label);
  const headline = () => [view.root.querySelector("h1")?.textContent, view.root.querySelector("main > p")?.textContent];
  await until(() => has("Try again"));
  assert.deepEqual(headline(), ["Cannot reach jim-pc", "jim-pc isn't available right now. Still trying."]);
  assert.ok(!has("Forget jim-pc"), "no Forget in the first two minutes");
  // until reads the clock, so with the clock held the waits below count renders instead.
  mock.timers.enable({ apis: ["Date"], now: Date.now() });
  t.after(() => mock.timers.reset());
  mock.timers.tick(120_000);
  await settled(() => button(view.root, "Try again").click());
  for (let i = 0; i < 100 && !has("Forget jim-pc"); i++) await settled();
  assert.ok(has("Forget jim-pc"), "Forget is offered after two minutes");
  assert.ok(button(view.root, "Forget jim-pc").classList.contains("btn-link"), "as a quiet link, not the headline");
  assert.deepEqual(headline(), ["Cannot reach jim-pc", `jim-pc isn't available right now. ${refusedLongText("jim-pc")} Still trying.`], "the title stays, and the line says what to do");
  assert.ok(!has("Forget this machine"), "there is no stop screen");
  assert.ok(has("Try again"), "and it is still tried");
});

test("the remote page with no link says what it is for, how to pair from Settings, and in Safari on iPhone about the Home Screen", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/");
  const machine = (id: string, name: string) => ({ id, name, token: id }) as unknown as Machine;
  const remote = (machines: Machine[]) =>
    ({
      secure: { backoff: () => ({ delay: () => 600_000, ended: () => {} }) },
      vault: { machines: async () => machines, pending: async () => [] },
      tunnels: () => Promise.reject(new Error("offline")),
    }) as unknown as Remote;
  const words = (root: HTMLElement) => root.textContent!.replace(/\s+/g, " ");
  const route = "Settings > Devices > Pair a device";

  onIPhone(t);
  const none = await mount(h(RemoteRoot, { remote: remote([]), incoming: incomingLinks(undefined) }));
  t.after(() => none.unmount());
  await until(() => words(none.root).includes(scanToPairText));
  assert.equal(none.root.querySelector("h1")!.nextElementSibling!.textContent, landingText, "the line under the title says what the page is for");
  assert.ok(scanToPairText.includes(route) && addDesktopText.includes(route), "both name the Settings page the code is on");
  assert.ok(!words(none.root).includes(addDesktopText), "with nothing paired there is no other desktop to add");
  const hint = [...none.root.querySelectorAll("p")].filter((p) => p.textContent === homeScreenText);
  assert.equal(hint.length, 1, "the Home Screen is mentioned once");
  assert.ok(button(none.root, "Pair this device"));
  // Scanning is the one path shown; a pasted link and email wait under Other ways to pair.
  const other = none.root.querySelector<HTMLDetailsElement>("details.remote-other")!;
  assert.equal(other.open, false);
  assert.equal(other.querySelector("summary")!.textContent, "Other ways to pair");
  assert.ok(other.contains(button(none.root, "Pair this device")) && other.contains(button(none.root, "Email me a link")));
  assert.equal(none.root.querySelectorAll(".btn-primary").length, 0, "nothing on the page competes with scanning");
  const bad = await mount(h(RemoteRoot, { remote: remote([]), incoming: incomingLinks("pair=broken") }));
  t.after(() => bad.unmount());
  await until(() => bad.root.textContent!.includes("That pairing link is incomplete"));
  // It says what to do: copy all of it, or make a new one.
  assert.ok(bad.root.textContent!.includes(incompleteLinkText));
  assert.match(incompleteLinkText, /Copy all of it, or make a new one on your desktop with Pair a device\.$/);
  assert.equal(bad.root.querySelector<HTMLDetailsElement>("details.remote-other")!.open, true, "a bad link opens the other ways");

  const one = await mount(h(RemoteRoot, { remote: remote([machine("a", "jim-pc")]), incoming: incomingLinks(undefined) }));
  t.after(() => one.unmount());
  await until(() => words(one.root).includes(addDesktopText));
  assert.ok(!words(one.root).includes(scanToPairText));
  await settled(() => button(one.root, "Forget jim-pc").click());
  assert.ok(words(one.root).includes("Forget jim-pc? You will need a new pairing link."));
  assert.ok(button(one.root, "Forget"));

  // The page calls what it pairs with a desktop, as the app and the email and QR pairing do.
  for (const root of [none.root, one.root]) assert.doesNotMatch(words(root), /\b(machines?|computers?)\b/i);
});

test("before its first connection a remote phone names the machine it is opening", async (t) => {
  const host = new FakeHost();
  host.down = true;
  const app = deskController(createClient(host.connect, { backoff: [600_000] }), memoryStorage(), 400, "build-01");
  t.after(() => (app.dispose(), app.transport.close()));
  const view = await mount(h(App.Provider, { value: app }, h(Connecting, null)));
  t.after(() => view.unmount());
  assert.equal(view.root.querySelector("b")?.textContent, "Connecting to build-01...");
});

test("a phone waiting to be verified keeps its safety code up, for the Verify dialog on the machine", async (t) => {
  const code = ["11904", "55210", "38476", "02219", "85530", "64127", "90358", "11746"];
  const pairing: Pairing = { state: { step: "waiting", machine: "build-01", code }, watch: () => () => {}, matches: async () => {}, doesNotMatch: async () => {}, stop() {} };
  const view = await mount(h(PairingView, { pairing, onLeave: () => {}, onDone: async () => {} }));
  t.after(() => view.unmount());
  const words = view.root.textContent!;
  assert.ok(words.includes(verifyThereText("build-01")));
  assert.ok(code.every((c) => words.includes(c)), "each group of the code is shown");
  assert.match(verifyThereText("build-01"), /choose Verify/, "it names the button the machine shows");
});

/** Makes the page's browser Safari on an iPhone, in a tab, until the test ends. */
function onIPhone(t: { after(f: () => unknown): void }) {
  const was = Object.getOwnPropertyDescriptor(Navigator.prototype, "platform");
  Object.defineProperty(navigator, "platform", { value: "iPhone", configurable: true });
  t.after(() => {
    delete (navigator as { platform?: string }).platform;
    if (was) Object.defineProperty(Navigator.prototype, "platform", was);
  });
}

test("the Home Screen is spoken of in Safari on iPhone and iPad only, and not from the Home Screen", async (t) => {
  const shown = (place: PushPlace) => HomeScreenHint({ place }) !== null;
  assert.ok(shown({ platform: "iPhone", touchPoints: 5, standalone: false }));
  assert.ok(shown({ platform: "MacIntel", touchPoints: 5, standalone: false }), "an iPad says it is a Mac");
  assert.ok(!shown({ platform: "iPhone", touchPoints: 5, standalone: true }), "opened from the Home Screen");
  assert.ok(!shown({ platform: "Linux armv8l", touchPoints: 5, standalone: false }), "Android");
  assert.ok(!shown({ platform: "MacIntel", touchPoints: 0, standalone: false }), "a Mac");
  assert.match(homeScreenText, /tap Share, then Add to Home Screen, open Flockdeck from there, and use Other ways to pair/);
  const page = await mount(h(HomeScreenHint, { place: { platform: "Linux armv8l", touchPoints: 5, standalone: false } }));
  t.after(() => page.unmount());
  assert.equal(page.root.textContent, "");
});

test("a scanned link speaks of the Home Screen before the keys are made, not after", async (t) => {
  window.happyDOM.setURL("http://localhost/");
  onIPhone(t);
  const remote = {
    secure: { backoff: () => ({ delay: () => 600_000, ended: () => {} }) },
    vault: { machines: async () => [], machine: async () => undefined, pending: async () => [] },
    tunnels: () => Promise.reject(new Error("offline")),
  } as unknown as Remote;
  const fragment = `#1.${"A".repeat(22)}.${"A".repeat(22)}.${"A".repeat(64)}`;
  const named = await mount(h(RemoteRoot, { remote, incoming: incomingLinks(fragment) }));
  t.after(() => named.unmount());
  await until(() => named.root.querySelector("h1")?.textContent === "Pair this device");
  assert.ok(named.root.textContent!.includes(homeScreenText), "the name step, before Pair, says it");
  const code = ["11904", "55210", "38476", "02219", "85530", "64127", "90358", "11746"];
  const pairing: Pairing = { state: { step: "code", machine: "build-01", code, sameName: false }, watch: () => () => {}, matches: async () => {}, doesNotMatch: async () => {}, stop() {} };
  const shown = await mount(h(PairingView, { pairing, onLeave: () => {}, onDone: async () => {} }));
  t.after(() => shown.unmount());
  assert.ok(!shown.root.textContent!.includes(homeScreenText), "once the keys exist it is too late to say it");
});

test("while the keys are made the phone says why to save the passkey the browser asks for", async (t) => {
  const pairing: Pairing = { state: { step: "creating" }, watch: () => () => {}, matches: async () => {}, doesNotMatch: async () => {}, stop() {} };
  const view = await mount(h(PairingView, { pairing, onLeave: () => {}, onDone: async () => {} }));
  t.after(() => view.unmount());
  assert.ok(view.root.textContent!.includes(passkeyText));
  assert.match(passkeyText, /Save it/, "it says what to do with the prompt");
});

test("a finished pairing that cannot open its machine says so, and offers the list and another try", async (t) => {
  const pairing: Pairing = { state: { step: "done", id: "m1", machine: "build-01" }, watch: () => () => {}, matches: async () => {}, doesNotMatch: async () => {}, stop() {} };
  const opened: string[] = [];
  let left = 0;
  const view = await mount(h(PairingView, { pairing, onLeave: () => left++, onDone: async (id: string) => (opened.push(id), Promise.reject(new Error("storage"))) }));
  t.after(() => view.unmount());
  await until(() => !!view.root.textContent?.includes("could not open build-01"));
  assert.deepEqual(opened, ["m1"]);
  await settled(() => button(view.root, "Continue").click());
  assert.deepEqual(opened, ["m1", "m1"]);
  await settled(() => button(view.root, "Back").click());
  assert.equal(left, 1);
});

test("with browser storage closed to the page, asking for a link by email adds nothing to what the page already says", { timeout: 20000 }, async (t) => {
  // This runner has no IndexedDB, as a browser that keeps it from the page has none.
  const remote = {
    secure: { backoff: () => ({ delay: () => 600_000, ended: () => {} }) },
    vault: createVault(indexedKeyValue("closed")),
    tunnels: () => Promise.reject(new Error("offline")),
    ask: () => Promise.reject(new Error("unreachable")),
  } as unknown as Remote;
  const view = await mount(h(RemoteRoot, { remote, incoming: incomingLinks(undefined) }));
  t.after(() => view.unmount());
  const storage = "Could not open browser storage. Pair from a normal window, not a private one.";
  await until(() => view.root.textContent!.includes(storage));
  const field = view.root.querySelector<HTMLInputElement>("form.remote-email input")!;
  await settled(() => {
    field.value = "sam@example.com";
    field.dispatchEvent(new InputEvent("input", { bubbles: true }));
  });
  await settled(() => button(view.root, "Email me a link").click());
  await until(() => !view.root.textContent!.includes("Sending..."));
  await settled();
  assert.equal(view.root.textContent!.split(storage).length - 1, 1, "the storage message shows once");
  assert.doesNotMatch(view.root.textContent!, /Could not reach/);
});

test("a pairing that reached another machine, or a desktop that did not pair by email, says what to do next", async (t) => {
  const pairing: Pairing = { state: { step: "wrongHost" }, watch: () => () => {}, matches: async () => {}, doesNotMatch: async () => {}, stop() {} };
  const wrong = await mount(h(PairingView, { pairing, onLeave: () => {}, onDone: async () => {} }));
  t.after(() => wrong.unmount());
  assert.match(wrong.root.textContent!, /Nothing was sent\. Make a new link on your desktop/);
  const email: EmailPairing = { state: { step: "desktops", desktops: [{ name: "build-01", state: { step: "failed" } }] }, watch: () => () => {}, stop() {} };
  const failed = await mount(h(EmailPairingView, { pairing: email, onLeave: () => {}, onOpen: async () => {}, onConfirm: async () => {} }));
  t.after(() => failed.unmount());
  assert.match(failed.root.textContent!, /This desktop did not pair\. Check that Flockdeck is running on it, then ask for a new link\./);
});

test("a watching phone sees the checks on the review tab, which it may read", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.role = "watch";
  // Counted by check, as the desk counts them: a run of a check since removed is not one.
  const ran = (name: string, exit: number) => ({ projectId: p.id, commit: host.checks.commit, name, command: "make " + name, exit, startedAt: "", logFile: name });
  host.checks = {
    ...host.checks,
    present: true,
    checks: [{ name: "test", command: "make test" }, { name: "lint", command: "make lint" }],
    runs: [ran("test", 0), ran("gone", 1)],
  };
  const app = deskController(createClient(host.connect), memoryStorage(), 400);
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  app.store.set({ projectId: p.id });
  const view = await mount(h(App.Provider, { value: app }, h(Review, { onOpen: () => {} })));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector(".phone-summary"));
  assert.equal(view.root.querySelector(".phone-summary")!.textContent, "Checks: 1 passed, 1 not run");
});

test("from another tab, the Sessions tab counts the sessions waiting for an answer", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Moves", { state: "working" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  await until(() => !!app.state.sessions);
  await settled(() => button(view.root, "Files").click());
  const sessionsTab = () => view.root.querySelector(".phone-tabs button")!.textContent;
  assert.equal(sessionsTab(), "Sessions");
  await settled(() => host.setSession(s.id, { state: "waiting", waitingFor: "permission", tool: "Bash" }));
  await until(() => sessionsTab() === "Sessions 1 waiting");
  await settled(() => host.setSession(s.id, { state: "working" }));
  await until(() => sessionsTab() === "Sessions");
});

test("a push tap with more than one session waiting shows the Sessions tab", { timeout: 20000 }, async (t) => {
  const sw = fakeServiceWorker();
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.addSession(p.id, "Moves", { state: "waiting", waitingFor: "permission", tool: "Bash" });
  host.addSession(p.id, "Prunes", { state: "waiting", waitingFor: "permission", tool: "Bash" });
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: false })));
  t.after(() => view.unmount());
  await until(() => !!app.state.sessions);
  await settled(() => button(view.root, "Files").click());
  const current = () => view.root.querySelector('.phone-tabs [aria-current="page"]')?.textContent;
  assert.equal(current(), "Files");
  // The page is open when the notification is tapped.
  await settled(() => sw.dispatchEvent(new MessageEvent("message", { data: tapMessage })));
  // The tab counts the sessions that wait. The tap reads the devices first.
  await until(() => current() === "Sessions 2 waiting");
  assert.ok(view.root.querySelector(".phone-back") === null, "no session is opened");
});

test("the usage popover says it is open, keeps Esc after its switch saves, and leaves the focus where you clicked", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.usage);
  const outside = document.createElement("input");
  document.body.appendChild(outside);
  t.after(() => outside.remove());
  const view = await mount(h(App.Provider, { value: app }, h(UsageButton, {})));
  t.after(() => view.unmount());
  const chip = view.root.querySelector<HTMLButtonElement>(".usage .chip")!;
  assert.equal(chip.getAttribute("aria-expanded"), "false");
  await settled(() => chip.click());
  assert.equal(chip.getAttribute("aria-expanded"), "true");
  const pop = () => view.root.querySelector<HTMLElement>(".usage-pop");
  await until(() => !!pop());

  // The switch is disabled while it saves; the browser then drops its focus.
  let release = () => {};
  app.setStatusLine = () => new Promise<void>((r) => (release = r));
  const toggle = pop()!.querySelector<HTMLInputElement>('input[role="switch"]')!;
  toggle.focus();
  await settled(() => toggle.click());
  toggle.blur();
  await settled(() => release());
  assert.ok(pop()!.contains(document.activeElement), "the focus is back in the popover");
  await settled(() => document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true })));
  assert.equal(pop(), null);
  assert.ok(document.activeElement === chip, "Esc gives the focus back to the chip");

  // Closed by a click elsewhere, the focus stays where the click put it.
  await settled(() => chip.click());
  await settled(() => {
    outside.focus();
    outside.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true }));
  });
  assert.equal(pop(), null);
  assert.ok(document.activeElement === outside, "the focus stays where the click put it");
});

test("the arrow keys, Home and End move the focus along a tab strip", { timeout: 20000 }, async (t) => {
  const closed: string[] = [];
  const strip = h(
    "div",
    { role: "tablist" },
    ["a", "b", "c"].map((name, i) => h(TabControl, { key: name, title: name, selected: i === 0, onClose: () => closed.push(name) })),
  );
  const view = await mount(strip);
  t.after(() => view.unmount());
  const tabs = [...view.root.querySelectorAll<HTMLElement>('[role="tab"]')];
  const at = () => tabs.indexOf(document.activeElement as HTMLElement);
  const press = (key: string) => settled(() => document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true })));
  tabs[0]!.focus();
  await press("ArrowRight");
  assert.equal(at(), 1);
  await press("End");
  assert.equal(at(), 2);
  await press("ArrowRight");
  assert.equal(at(), 0, "Right wraps to the first");
  await press("ArrowLeft");
  assert.equal(at(), 2, "Left wraps to the last");
  await press("Home");
  assert.equal(at(), 0);
  // Delete still closes the focused tab.
  await press("Delete");
  assert.deepEqual(closed, ["a"]);
});

// A page opened by a tap on a push notification is marked ?from=push. The
// phone took the mark out of the address; the desk left it there.
test("the desk takes the push mark out of the address too", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/?from=push#k");
  t.after(() => window.happyDOM.setURL("http://localhost/"));
  const host = new FakeHost();
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  app.store.set({ width: "wide" });
  const view = await mount(h(App.Provider, { value: app }, h(Adaptive, { desk: () => h("p", null, "desk") })));
  t.after(() => view.unmount());
  assert.match(view.root.textContent ?? "", /desk/);
  assert.equal(location.search + location.hash, "#k");
});

// Pressed as Safari does: the button gets the pointer and the click, not the focus.
async function press(b: HTMLElement): Promise<void> {
  await settled(() => {
    b.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true }));
    b.click();
  });
}
const key = (k: string) => settled(() => document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true })));

test("a dialog gives the focus back to the button that opened it, though the click did not focus it", { timeout: 20000 }, async (t) => {
  function Opens() {
    const [open, setOpen] = useState(false);
    return h("div", null, [
      h("button", { type: "button", class: "opens", onClick: () => setOpen(true) }, "Rename"),
      open && h(Dialog, { title: "Rename", onCancel: () => setOpen(false), actions: h("button", { type: "button" }, "Save"), children: null }),
    ]);
  }
  const view = await mount(h(Opens, {}));
  t.after(() => view.unmount());
  const opens = view.root.querySelector<HTMLElement>(".opens")!;
  await press(opens);
  assert.ok(view.root.querySelector(".dialog")?.contains(document.activeElement), "the dialog has the focus");
  await key("Escape");
  assert.ok(view.root.querySelector(".dialog") === null);
  assert.ok(document.activeElement === opens, "the focus is back on Rename");
});

test("a menu with no item enabled still closes on Esc", { timeout: 20000 }, async (t) => {
  function Opens() {
    const menu = useMenu();
    return h("div", null, [
      h("button", { type: "button", class: "opens", onClick: (e: Event) => menu.open(e, [{ label: "End", run: () => {}, disabled: true }]) }, "Session menu"),
      menu.node,
    ]);
  }
  const view = await mount(h(Opens, {}));
  t.after(() => view.unmount());
  const opens = view.root.querySelector<HTMLElement>(".opens")!;
  await press(opens);
  const menu = () => view.root.querySelector(".menu");
  assert.ok(menu()?.contains(document.activeElement), "the menu has the focus");
  await key("Escape");
  assert.equal(menu(), null);
  assert.ok(document.activeElement === opens, "the focus is back on the menu button");
});

// The phone listed a session it had just started before reading the list
// again; the desk did not, and a list that could not be read left its new
// tab saying the session was gone.
test("a session started on the desk is shown even if the list cannot be read again", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions);
  app.switchProject(p.id);
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: "/work/orchard" })));
  t.after(() => view.unmount());
  host.failing.add("sessions.list");
  await settled(() => button(view.root, "Start session").click());
  await until(() => app.activeTab()?.kind === "session");
  const tab = app.activeTab();
  assert.ok(tab?.kind === "session" && app.state.sessions?.some((s) => s.id === tab.sessionId), "the new session is not listed");
});

// The host leaves an open conversation out of Earlier, but the list was read
// only once, so one just resumed was still offered.
test("Earlier is read again after Resume", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  host.earlier = [{ conversationId: "c-1", title: "Planting", updatedAt: "2026-12-01T10:00:00Z" }];
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => !!app.state.sessions);
  app.switchProject(p.id);
  const view = await mount(h(App.Provider, { value: app }, h(SessionsTool, {})));
  t.after(() => view.unmount());
  await settled(() => button(view.root, "Earlier").click());
  await until(() => view.root.textContent!.includes("Planting"));
  const reads = () => host.calls.filter((c) => c.method === "sessions.listEarlier").length;
  const before = reads();
  host.earlier = [];
  await settled(() => button(view.root, "Resume").click());
  await until(() => reads() > before);
  await until(() => view.root.textContent!.includes("No earlier conversations"));
});

// Turning push off on a browser that cannot push did nothing, and the host
// went on pushing to this device.
test("push is turned off at the host even where the browser cannot push", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.push = { key: "k", self: "d1", devices: [{ id: "d1", name: "This phone", kinds: { waiting: true, finished: false, error: true } }] };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(PushDevices, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector('input[role="switch"]'));
  const on = view.root.querySelector<HTMLInputElement>('input[role="switch"]')!;
  assert.ok(on.checked && !on.disabled);
  await settled(() => on.click());
  await until(() => host.calls.some((c) => c.method === "push.unsubscribe"));
  assert.deepEqual(host.push.devices, []);
});

test("Push to this device says its default, and push without a relay key leads to Remote and account", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.push = { key: "", self: "d1", devices: [] };
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected");
  const view = await mount(h(App.Provider, { value: app }, h(PushDevices, {})));
  t.after(() => view.unmount());
  await until(() => !!view.root.querySelector('input[role="switch"]'));
  const sw = view.root.querySelector<HTMLInputElement>('input[role="switch"]')!;
  assert.match(document.getElementById(sw.getAttribute("aria-describedby")!)!.textContent!, /Off by default\.$/);
  assert.ok(view.root.textContent!.includes(pushNeedsText));
  await settled(() => button(view.root, "Remote and account").click());
  assert.equal(app.state.settingsPage, "remote");
});

// Start refused an effort level on an older Claude Code, after the form had
// shown the command as if it would run.
for (const where of ["desk", "phone"] as const) {
  test(`on the ${where}, a start the host would refuse dims Start with why, beside it`, { timeout: 20000 }, async (t) => {
    const { Start } = await import("../src/phone/start/Start.tsx");
    const host = new FakeHost();
    const p = host.addProject("orchard", "/work/orchard");
    host.previewNote = "An effort level needs Claude Code 2.1.341 or later.";
    const app = deskController(createClient(host.connect), memoryStorage());
    t.after(() => app.dispose());
    await until(() => !!app.state.sessions);
    app.switchProject(p.id);
    const form = where === "desk" ? h(NewSession, { checkout: "/work/orchard" }) : h(Start, { onStarted: () => {} });
    const view = await mount(h(App.Provider, { value: app }, form));
    t.after(() => view.unmount());
    const start = () => [...view.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === "Start session")!;
    await until(() => start()?.getAttribute("aria-disabled") === "true");
    assert.equal(start().parentElement!.textContent!.includes(host.previewNote), true, "said beside Start");
    await settled(() => start().click());
    assert.ok(!host.calls.some((c) => c.method === "sessions.start"), "nothing is started");
    host.previewNote = undefined;
    // Changing a field reads the preview again.
    const first = view.root.querySelector<HTMLTextAreaElement>("textarea")!;
    await settled(() => {
      first.value = "Fix the login";
      first.dispatchEvent(new Event("input", { bubbles: true }));
    });
    await until(() => start().getAttribute("aria-disabled") !== "true");
  });
}

test("on the remote page, a Forget that fails keeps the desktop and says why, in place", { timeout: 20000 }, async (t) => {
  window.happyDOM.setURL("http://localhost/");
  const machines = [{ id: "a", name: "jim-pc", token: "a" }] as unknown as Machine[];
  const remote = {
    secure: { backoff: () => ({ delay: () => 600_000, ended: () => {} }) },
    vault: { machines: async () => machines, pending: async () => [], forget: () => Promise.reject(new Error("storage is closed to this page")) },
    tunnels: () => Promise.reject(new Error("offline")),
  } as unknown as Remote;
  const view = await mount(h(RemoteRoot, { remote, incoming: incomingLinks(undefined) }));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Forget jim-pc"));
  await settled(() => button(view.root, "Forget jim-pc")!.click());
  await settled(() => button(view.root, "Forget")!.click());
  await until(() => !!view.root.querySelector('[role="alert"]'));
  assert.equal(view.root.querySelector('[role="alert"]')!.textContent, "jim-pc is still paired with this device. Storage is closed to this page.");
  assert.ok(button(view.root, "Open jim-pc"), "it is still listed");
  assert.ok(button(view.root, "Forget"), "and Forget can be tried again");
});

test("adding or replacing an API key says which sessions use it", { timeout: 20000 }, async (t) => {
  const { ClaudeSettings, keyTakesEffect } = await import("../src/settings/claude/ClaudeSettings.tsx");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projects?.length);
  await settled(() => app.switchProject(p.id));
  const view = await mount(h(App.Provider, { value: app }, h(ClaudeSettings, {})));
  t.after(() => view.unmount());
  await until(() => view.root.textContent!.includes("Add key"));
  await settled(() => button(view.root, "Add key").click());
  assert.match(document.querySelector('[role="dialog"]')!.textContent!, new RegExp(keyTakesEffect.replace(/\./g, "\\.")));
});

test("a desktop paired by email is unconfirmed on this device until the codes are said to match", async (t) => {
  const email: EmailPairing = {
    state: { step: "desktops", desktops: [{ name: "build-01", state: { step: "done", id: "m1", code: ["11111", "22222"], sameName: false } }] },
    watch: () => () => {},
    stop() {},
  };
  const confirmed: string[] = [];
  const view = await mount(h(EmailPairingView, { pairing: email, onLeave: () => {}, onOpen: async () => {}, onConfirm: async (id: string) => void confirmed.push(id) }));
  t.after(() => view.unmount());
  assert.match(view.root.textContent!, /Not confirmed\./);
  await settled(() => button(view.root, "The codes match").click());
  await until(() => view.root.textContent!.includes("Confirmed."));
  assert.deepEqual(confirmed, ["m1"]);
  assert.doesNotMatch(view.root.textContent!, /Not confirmed/);
});

test("a push tap for a permission opens its card even when the requests are read after the sessions", { timeout: 20000 }, async (t) => {
  fakeServiceWorker();
  window.happyDOM.setURL("http://localhost/phone");
  const host = new FakeHost();
  const p = host.addProject("orchard", "/work/orchard");
  const s = host.addSession(p.id, "Prunes", { state: "waiting", waitingFor: "permission", tool: "Bash" });
  host.requests.push({ id: "r1", sessionId: s.id, kind: "permission", toolName: "Bash", toolInput: { command: "rm -rf build" }, openedAt: "2026-12-05T10:00:00Z", outcome: "open" });
  // On a slow link the list of requests comes after the sessions.
  host.holding.add("requests.list");
  const app = deskController(createClient(host.connect), memoryStorage());
  t.after(() => app.dispose());
  const view = await mount(h(App.Provider, { value: app }, h(PhoneShell, { fromPush: true })));
  t.after(() => view.unmount());
  await until(() => !!app.state.sessions?.length);
  await settled();
  await settled(() => host.release());
  await until(() => view.root.querySelector("h1")?.textContent === "Prunes");
  await until(() => [...view.root.querySelectorAll("button")].some((b) => b.textContent === "Allow"), 5000);
});

test("a session that fails to start on a fault of the host says to try again and where the log has it", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  const { HostError } = await import("../src/net/transport.ts");
  const transport = createClient(host.connect);
  const call = transport.call.bind(transport);
  transport.call = ((m: never, p: never) => (m === "sessions.start" ? Promise.reject(new HostError("internal", "something went wrong", "ab12cd34")) : call(m, p))) as typeof transport.call;
  const app = deskController(transport, memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId && typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  await until(() => !isOff(button(view.root, "Start session")));
  await settled(() => button(view.root, "Start session").click());
  await until(() => /The session did not start/.test(view.root.textContent!));
  assert.match(view.root.textContent!, /Something went wrong on .+\. Try again\. If it happens again, the Flockdeck log, under Settings, Help and logs, has error ab12cd34/);
});

test("a session that did not start is said in an alert that holds its words, not its buttons or the output they show", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  const { HostError } = await import("../src/net/transport.ts");
  const transport = createClient(host.connect);
  const call = transport.call.bind(transport);
  transport.call = ((m: never, p: never) => (m === "sessions.start" ? Promise.reject(new HostError("claude", "claude exited", "line one of the output")) : call(m, p))) as typeof transport.call;
  const app = deskController(transport, memoryStorage());
  t.after(() => app.dispose());
  await until(() => app.state.conn.status === "connected" && !!app.state.projectId && typeof app.state.status === "object");
  const view = await mount(h(App.Provider, { value: app }, h(NewSession, { checkout: undefined })));
  t.after(() => view.unmount());
  await until(() => !isOff(button(view.root, "Start session")));
  await settled(() => button(view.root, "Start session").click());
  await until(() => /Claude did not start/.test(view.root.textContent!));
  await settled(() => button(view.root, "Show output").click());
  assert.match(view.root.textContent!, /line one of the output/);
  const alert = view.root.querySelector('[role="alert"]')!;
  assert.match(alert.textContent!, /^Claude did not start/);
  assert.equal(alert.querySelectorAll("button, a").length, 0, "its buttons are outside it");
  assert.doesNotMatch(alert.textContent!, /line one of the output/, "the output shown is not read out as an alert");
});

test("the desk says a lost connection is back once its dialog goes, and says nothing before it was lost", { timeout: 20000 }, async (t) => {
  const host = new FakeHost();
  host.addProject("orchard", "/work/orchard");
  const app = deskController(createClient(host.connect, { backoff: [0.05] }), memoryStorage());
  t.after(() => (app.dispose(), app.transport.close()));
  const view = await mount(h(App.Provider, { value: app }, h(Disconnected, {})));
  t.after(() => view.unmount());
  await until(() => app.state.conn.status === "connected");
  // Past the moment an announcement is made.
  await new Promise((r) => setTimeout(r, 250));
  assert.ok(!said.get().text.includes("again"), "a first connection is not a return");
  host.down = true;
  host.disconnect();
  await until(() => !!document.querySelector("[role=dialog]"));
  host.down = false;
  await until(() => !document.querySelector("[role=dialog]"));
  await until(() => said.get().text === `Connected to ${app.machine} again.`);
});
