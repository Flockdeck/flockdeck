// Starting a session on a computer short of memory: the host's words are
// shown with Start anyway and Cancel, on the desk and on the phone, and only
// Start anyway starts it.
import "./dom.ts";
import { test } from "node:test";
import assert from "node:assert/strict";
import { h } from "preact";
import { App } from "../src/app/ctx.ts";
import { Dialogs } from "../src/app/Overlays.tsx";
import { deskController } from "./deskapp.ts";
import { memoryStorage } from "../src/app/storage.ts";
import { createClient } from "../src/net/client.ts";
import { FakeHost } from "../src/net/fake.ts";
import { NewSession } from "../src/sessions/new/NewSession.tsx";
import { Start } from "../src/phone/start/Start.tsx";
import { button, mount, settled, until } from "./dom.ts";

const said = "This computer has 1.2 GB free. Each Claude Code session uses about 450 MB.";

for (const where of ["desk", "phone"] as const) {
  test(`on the ${where}, a start that would leave memory low is asked about first`, { timeout: 20000 }, async (t) => {
    const host = new FakeHost();
    const p = host.addProject("orchard", "/work/orchard");
    host.lowMemory = said;
    const app = deskController(createClient(host.connect), memoryStorage());
    t.after(() => app.dispose());
    await until(() => !!app.state.sessions && !!app.project);
    app.store.set({ projects: host.projects, projectId: p.id });
    const form = where === "desk" ? h(NewSession, { checkout: undefined }) : h(Start, { onStarted: () => {} });
    const view = await mount(h(App.Provider, { value: app }, h("div", {}, form, h(Dialogs, {}))));
    t.after(() => view.unmount());
    const start = () => [...view.root.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === "Start session")!;
    await until(() => !!start() && start().getAttribute("aria-disabled") !== "true");

    await settled(() => start().click());
    await until(() => !!view.root.querySelector(".confirm-text"));
    assert.equal(view.root.querySelector(".confirm-text")!.textContent, said);
    await settled(() => button(view.root, "Cancel").click());
    assert.equal(view.root.querySelector(".confirm-text"), null);
    assert.equal(host.sessions.length, 0, "Cancel starts nothing");

    await settled(() => start().click());
    await until(() => !!view.root.querySelector(".confirm-text"));
    await settled(() => button(view.root, "Start anyway").click());
    await until(() => host.sessions.length === 1);
    await until(() => !view.root.querySelector(".confirm-text"));
  });
}
