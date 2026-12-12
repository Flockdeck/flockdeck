// The host's settings as this window holds them, and saving a change to them.
import type { Settings, SettingsPatch } from "../../../proto/ts/proto.ts";
import type { Transport } from "../net/transport.ts";
import type { State } from "../app/controller.ts";
import type { Store } from "../app/store.ts";

/** What the settings need from the window. */
export interface SettingsWindow {
  readonly store: Store<Pick<State, "settings">>;
  readonly transport: Pick<Transport, "call">;
  attempt(action: () => Promise<unknown>): Promise<boolean>;
  failed(what: string, e: unknown): void;
  say(text: string): void;
}

export class HostSettings {
  #w: SettingsWindow;
  /** The host's settings have been read, so a change to them can be saved. */
  #read = false;

  constructor(w: SettingsWindow) {
    this.#w = w;
  }

  #show(settings: Settings): void {
    // On the page first, for what reads it as the settings change, such as a terminal's colours.
    globalThis.document?.documentElement.style.setProperty("--bl", settings.accent);
    this.#w.store.set({ settings });
  }

  /** The host sent its settings. */
  changed(settings: Settings): void {
    this.#read = true;
    this.#show(settings);
  }

  async read(): Promise<void> {
    await this.#w.transport.call("settings.get", {}).then(
      (s) => this.changed(s),
      (e) => this.#w.failed("The settings could not be read, so changes to them are not saved", e),
    );
  }

  /** Applies a change at once, and puts the old value back if it is not saved. */
  async save(patch: SettingsPatch): Promise<boolean> {
    // The change was made over the defaults on screen, not over the host's.
    if (!this.#read) {
      await this.read();
      if (this.#read) this.#w.say("The settings have loaded. Make the change again.");
      return false;
    }
    const before = this.#w.store.get().settings;
    this.#show({ ...before, ...patch } as Settings);
    const ok = await this.#w.attempt(async () => this.#show(await this.#w.transport.call("settings.set", patch)));
    if (!ok) this.#show(before);
    return ok;
  }
}
