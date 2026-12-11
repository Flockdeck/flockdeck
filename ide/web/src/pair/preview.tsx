// The dev server's look at what only a relay would show: ?fake=remote and
// ?fake=view draw the window as a remote device has it, and ?pair=<step> draws
// one pairing screen. Not part of the production build.
import { render } from "preact";
import "../devices/devices.css";
import { App } from "../app/ctx.ts";
import type { Controller } from "../app/controller.ts";
import { Shell } from "../app/Shell.tsx";
import { ContextMenus } from "../app/contextmenu.tsx";
import { RemoteContext } from "../devices/Remote.tsx";
import { Adaptive } from "../phone/app/Adaptive.tsx";
import { PairingView } from "./RemoteRoot.tsx";
import type { Pairing, PairState } from "./pairing.ts";

export function previewRemote(app: Controller, into: HTMLElement): void {
  render(
    <App.Provider value={app}>
      <RemoteContext.Provider value={{ machineId: "preview", leave: () => {}, forget: () => {}, trouble: undefined }}>
        <Adaptive desk={() => <Shell />} />
      </RemoteContext.Provider>
      <ContextMenus say={(text) => app.say(text)} />
    </App.Provider>,
    into,
  );
}

export function previewPairing(step: string, into: HTMLElement): void {
  const state = {
    step,
    id: "d1",
    machine: "build-01",
    deviceName: "Work laptop",
    code: ["11904", "55210", "38476", "02219", "85530", "64127", "90358", "11746"],
    sameName: false,
  } as unknown as PairState;
  const pairing = { state, watch: () => () => {}, stop: () => {}, matches: async () => {}, doesNotMatch: async () => {} } as unknown as Pairing;
  render(<PairingView pairing={pairing} onLeave={() => {}} onDone={async () => {}} />, into);
}
