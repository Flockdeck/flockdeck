// General settings and shortcuts. Every change saves at once.
import { useEffect, useState } from "preact/hooks";
import type { Autostart, TerminalSettings } from "../../../proto/ts/proto.ts";
import { Button, Dialog, Input, Select, Status, Switch, ErrorText } from "../controls/index.ts";
import { todoWords } from "../todo/model.ts";
import { isMac, useApp, useAppPick } from "../app/ctx.ts";
import { capital, plural, sentence, visible } from "../app/text.ts";
import { useStore } from "../app/store.ts";
import { accents, defaults, bindingOf, changedOn, shortcutsPatch, clash, comboLabel, comboOf, rebind, refused, shortcutList, type Shortcut } from "./model.ts";
import { hostHas } from "../app/hostcaps.ts";
import { OwnerButton } from "../app/owner.tsx";
import { useAction } from "../app/action.ts";
import { deviceNote } from "./Row.tsx";
import { atDefaults, before as restoreBefore, pageDefaults } from "./restore.ts";
import { turnOnAtComputer } from "../devices/model.ts";

function Record({ id, onClose }: { id: Shortcut; onClose: () => void }) {
  const app = useApp();
  const { settings } = useAppPick("settings");
  const [combo, setCombo] = useState<string>();
  const action = shortcutList.find((s) => s.id === id)!;
  useEffect(() => {
    app.store.set({ recording: true });
    const onKey = (e: KeyboardEvent) => {
      // Esc cancels and Tab moves, so neither can be recorded.
      const pressed = comboOf(e, isMac());
      if (!pressed) return;
      e.preventDefault();
      e.stopPropagation();
      setCombo(pressed);
    };
    window.addEventListener("keydown", onKey, true);
    return () => {
      window.removeEventListener("keydown", onKey, true);
      app.store.set({ recording: false });
    };
  }, []);
  const changed = changedOn(settings);
  const why = combo ? refused(id, combo, changed) : undefined;
  const other = combo && !why ? clash(id, combo, changed) : undefined;
  const save = () => {
    void app.saveSettings(shortcutsPatch(rebind(changed, id, combo!)));
    onClose();
  };
  return (
    <Dialog
      title={`Change "${action.label}"`}
      onCancel={onClose}
      actions={
        <>
          <Button variant="primary" disabledReason={!combo || why ? "Press a shortcut first" : undefined} onClick={save}>
            Save
          </Button>
          <Button onClick={onClose}>Cancel</Button>
        </>
      }
    >
      <p>Press the new keys. Esc cancels.</p>
      <p role="status">
        <b>{combo ? comboLabel(combo, isMac()) : "Nothing yet"}</b>
      </p>
      {why && <ErrorText as="p">{why}</ErrorText>}
      {other && <p>Used by {other.label}. Saving swaps the two.</p>}
    </Dialog>
  );
}

/** A select's options, the default one marked so that it can be gone back to. */
const options = (values: (string | number)[], byDefault: string | number, label: (v: string | number) => string = String) =>
  values.map((v) => ({ value: String(v), label: String(v) === String(byDefault) ? `${label(v)} (default)` : label(v) }));

const cursors = ["block", "bar", "underline"].flatMap((c) => {
  const name = capital(c);
  return [
    { value: `${c}:true`, label: `${name}, blinking` },
    { value: `${c}:false`, label: `${name}, steady` },
  ];
}).map((o) => (o.value === `${defaults.terminal.cursor}:${defaults.terminal.cursorBlink}` ? { ...o, label: `${o.label} (default)` } : o));

/**
 * A typed setting's Save, with what it said once the host kept it, until the
 * field is typed in again. A switch or a list shows its change by itself.
 */
function useSaved(app: ReturnType<typeof useApp>) {
  const [said, setSaid] = useState<string>();
  return {
    said,
    typed: () => setSaid(undefined),
    save: (patch: Parameters<typeof app.saveSettings>[0], text: string) => void app.saveSettings(patch).then((ok) => setSaid(ok ? text : undefined)),
  };
}

/**
 * Puts the page's host settings back to their defaults, every device's at
 * once, so it says what it did and offers Undo until the page closes.
 */
function RestorePage({ patch }: { patch: Parameters<typeof restoreBefore>[1] }) {
  const app = useApp();
  const { settings } = useAppPick("settings", "conn");
  const [undo, setUndo] = useState<Parameters<typeof restoreBefore>[1]>();
  const restore = () => {
    const was = restoreBefore(settings, patch);
    void app.saveSettings(patch).then((ok) => setUndo(ok ? was : undefined));
  };
  return (
    <div class="actions">
      <Button variant="link" disabledReason={app.whyReadOnly ?? (atDefaults(settings, patch) ? "These are the defaults" : undefined)} onClick={restore}>
        Restore this page's defaults
      </Button>
      {undo && (
        <>
          <Status text={`Defaults restored, on every device that reaches ${app.machine}.`} class="muted" />
          <Button variant="link" onClick={() => void app.saveSettings(undo).then((ok) => ok && setUndo(undefined))}>
            Undo
          </Button>
        </>
      )}
    </div>
  );
}

function TodoSetting() {
  const app = useApp();
  const { settings } = useAppPick("settings", "conn");
  const saved = settings.todo.join(", ");
  const [text, setText] = useState(saved);
  const done = useSaved(app);
  useEffect(() => setText(saved), [saved]);
  const changed = todoWords(text).join(", ") !== saved;
  return (
    <>
      <h3>TODO</h3>
      <p class="muted">The TODO view lists comments with these words, matched as whole words in this letter case.</p>
      <Input label="TODO words" value={text} disabled={app.readOnly} onInput={(v) => (setText(v), done.typed())} />
      <div class="actions">
        <OwnerButton disabledReason={!changed ? "Nothing changed" : todoWords(text).length === 0 ? "Type at least one word" : undefined} onClick={() => done.save({ todo: todoWords(text) }, "Saved. The TODO view lists these words.")}>
          Save words
        </OwnerButton>
        <Button variant="link" disabledReason={saved === defaults.todo.join(", ") ? "These are the defaults" : app.whyReadOnly} onClick={() => done.save({ todo: defaults.todo }, "The default words are back.")}>
          Restore defaults
        </Button>
      </div>
      <Status text={done.said} class="muted" />
    </>
  );
}

/** Where the host finds js-debug, to debug Node.js programs, and what it found there. */
function DebugSetting() {
  const app = useApp();
  const { settings } = useAppPick("settings", "conn");
  const { adapters } = useStore(app.desk.debug.store);
  const saved = settings.debug?.jsDebug ?? "";
  const [text, setText] = useState(saved);
  const done = useSaved(app);
  useEffect(() => setText(saved), [saved]);
  const path = text.trim();
  return (
    <>
      <h3>Debugging</h3>
      <p class="muted">
        Node.js and TypeScript programs are debugged with js-debug. Give the path to its dapDebugServer.js, or leave this empty to use js-debug-adapter from the PATH.
      </p>
      <Input label="js-debug path" value={text} disabled={app.readOnly} onInput={(v) => (setText(v), done.typed())} />
      {adapters?.jsDebug && <p class="muted">Debugging Node.js with {visible(adapters.jsDebug)}.</p>}
      {adapters?.noJSDebug && <p class="muted">{sentence(visible(adapters.noJSDebug))}</p>}
      <div class="actions">
        <OwnerButton disabledReason={path === saved ? "Nothing changed" : undefined} onClick={() => done.save({ debug: { jsDebug: path } }, "Saved. The next debug session uses it.")}>
          Save path
        </OwnerButton>
        {/* Empty is the default: js-debug-adapter from the PATH. */}
        <Button variant="link" disabledReason={saved === defaults.debug.jsDebug ? "This is the default" : app.whyReadOnly} onClick={() => done.save({ debug: { jsDebug: defaults.debug.jsDebug } }, "Saved. The next debug session uses js-debug-adapter from the PATH.")}>
          Use the PATH
        </Button>
      </div>
      <Status text={done.said} class="muted" />
    </>
  );
}

/** Whether the host starts when the user signs in to its computer. Only that computer turns it on. */
function StartAtSignIn() {
  const app = useApp();
  const { conn } = useAppPick("conn");
  const [status, setStatus] = useState<Autostart>();
  const saving = useAction();
  useEffect(() => {
    if (conn.status !== "connected") return;
    void app.attempt(async () => setStatus(await app.transport.call("host.autostart", {})));
  }, [conn.status]);
  if (!status) return null;
  return (
    <>
      <h3>Startup</h3>
      <p class="muted">Flockdeck starts in the background with no window, and the sessions that were running start again.</p>
      <Switch
        label="Start Flockdeck when you sign in"
        checked={status.on}
        saving={!!saving.busy}
        disabledReason={app.whyReadOnly ?? (!status.on && !status.local ? turnOnAtComputer : undefined)}
        onChange={(on) => void saving.attempt(async () => setStatus(await app.transport.call("host.setAutostart", { on })))}
      />
    </>
  );
}

/** The settings of the window and the computer that are not the editor's, the terminal's or the keys'. */
export function General() {
  const app = useApp();
  const { settings } = useAppPick("settings", "conn", "projects", "projectId");
  const h = settings.history;
  const readOnly = app.readOnly;
  // From what most people change to what few do.
  return (
    <div class="settings-rows">
      <h3>Appearance</h3>
      <div class="field">
        <span class="field-label">Accent</span>
        <div class="swatches" role="group" aria-label="Accent">
          {accents.map((a) => (
            <button
              key={a.value}
              type="button"
              class="swatch"
              style={{ "--swatch": a.value }}
              aria-label={a.value === defaults.accent ? `${a.name} (default)` : a.name}
              title={a.value === defaults.accent ? `${a.name} (default)` : a.name}
              aria-pressed={settings.accent === a.value}
              disabled={readOnly}
              onClick={() => void app.saveSettings({ accent: a.value })}
            />
          ))}
        </div>
      </div>

      <h3>Layout</h3>
      <p class="muted">Drag a pane by its head to the left, right or bottom, or into the editor, or use Move to in its Options menu. {deviceNote}</p>
      <div>
        <Button onClick={() => app.resetLayout()}>Reset layout</Button>
      </div>

      <StartAtSignIn />

      {hostHas(app, "memoryAsk") && (
        <>
          <h3>Sessions</h3>
          <Switch
            label="Ask before starting a session when memory is low"
            byDefault={defaults.memoryAsk}
            hint="When a new session would leave less than 1.5 GB free, Flockdeck says how much is free and what a session uses, and you choose whether to start it."
            checked={settings.memoryAsk}
            disabledReason={app.whyReadOnly}
            onChange={(memoryAsk) => void app.saveSettings({ memoryAsk })}
          />
        </>
      )}

      <h3>Local history</h3>
      <p class="muted">Earlier versions of the text files in your projects, kept on this computer. Open one from a file's tab menu or the file tree.</p>
      <Select
        label="Keep versions for"
        value={String(h.keepDays)}
        disabled={readOnly}
        options={options([7, 14, 30, 90, 365], defaults.history.keepDays, (v) => plural(Number(v), "day"))}
        onInput={(v) => void app.saveSettings({ history: { ...h, keepDays: Number(v) } })}
      />
      <Select
        label="Space for versions"
        hint="The oldest versions go first once they take more than this."
        value={String(h.maxMB)}
        disabled={readOnly}
        options={options([64, 256, 1024, 4096], defaults.history.maxMB, (v) => (Number(v) < 1024 ? `${v} MB` : `${Number(v) / 1024} GB`))}
        onInput={(v) => void app.saveSettings({ history: { ...h, maxMB: Number(v) } })}
      />
      <RestorePage patch={generalDefaults(hostHas(app, "memoryAsk"))} />
    </div>
  );
}

/** General's defaults: memory asking only on a host that has it. */
const generalDefaults = (memoryAsk: boolean) => {
  const { memoryAsk: _, ...rest } = pageDefaults.general;
  return memoryAsk ? pageDefaults.general : rest;
};

/** How the editor shows code, the words the TODO view lists, and where the debugger is. */
export function EditorSettings() {
  const app = useApp();
  const { settings } = useAppPick("settings", "conn");
  return (
    <div class="settings-rows">
      <Switch
        label="Fold markers beside the line numbers"
        byDefault={defaults.editor.foldGutter}
        checked={settings.editor.foldGutter}
        disabledReason={app.whyReadOnly}
        onChange={(foldGutter) => void app.saveSettings({ editor: { ...settings.editor, foldGutter } })}
      />
      <Switch
        label="Sticky lines"
        byDefault={defaults.editor.stickyLines}
        hint="The first lines of the blocks you scroll into stay at the top."
        checked={settings.editor.stickyLines}
        disabledReason={app.whyReadOnly}
        onChange={(stickyLines) => void app.saveSettings({ editor: { ...settings.editor, stickyLines } })}
      />
      <Switch
        label="Inlay hints"
        byDefault={defaults.editor.inlayHints}
        hint="Types and parameter names from the language server, shown between the code."
        checked={settings.editor.inlayHints}
        disabledReason={app.whyReadOnly}
        onChange={(inlayHints) => void app.saveSettings({ editor: { ...settings.editor, inlayHints } })}
      />

      <TodoSetting />
      <DebugSetting />
      <RestorePage patch={pageDefaults.editor} />
    </div>
  );
}

/** How terminals look, and screen reader mode, which each device has its own. */
export function TerminalPage() {
  const app = useApp();
  const { settings, screenReader } = useAppPick("settings", "conn", "screenReader");
  const t = settings.terminal;
  const readOnly = app.readOnly;
  const terminal = (patch: Partial<TerminalSettings>) => void app.saveSettings({ terminal: { ...t, ...patch } });
  return (
    <div class="settings-rows">
      <Select
        label="Font size"
        value={String(t.fontSize)}
        disabled={readOnly}
        options={options([11, 12, 12.5, 13, 14, 15, 16, 17, 18], defaults.terminal.fontSize)}
        onInput={(v) => terminal({ fontSize: Number(v) })}
      />
      <Select
        label="Cursor"
        value={`${t.cursor}:${t.cursorBlink}`}
        disabled={readOnly}
        options={cursors}
        onInput={(v) => {
          const [cursor, blink] = v.split(":");
          terminal({ cursor: cursor!, cursorBlink: blink === "true" });
        }}
      />
      <Select
        label="Scrollback"
        hint="How many lines each terminal keeps to scroll back through."
        value={String(t.scrollback)}
        disabled={readOnly}
        options={options([1000, 5000, 10000, 50000, 100000], defaults.terminal.scrollback, (v) => `${v.toLocaleString()} lines`)}
        onInput={(v) => terminal({ scrollback: Number(v) })}
      />
      <Switch
        label="Screen reader mode"
        byDefault={false}
        hint={screenReaderHint}
        checked={screenReader}
        onChange={(on) => app.setScreenReader(on)}
      />
      <RestorePage patch={pageDefaults.terminal} />

    </div>
  );
}

/** The keyboard shortcuts, each changed by pressing the new keys. */
export function KeysSettings() {
  const app = useApp();
  const { settings } = useAppPick("settings", "conn");
  const [recording, setRecording] = useState<Shortcut>();
  const readOnly = app.readOnly;
  return (
    <div class="settings-rows">
      <h3>Keyboard shortcuts</h3>
      <p class="muted">{isMac() ? "JetBrains-style keys, as on a Mac. Windows and Linux keep their own." : "JetBrains-style keys, as on Windows and Linux. A Mac keeps its own."}</p>
      <dl class="settings-keys">
        {shortcutList.map((s) => (
          <div key={s.id}>
            <dt>{s.label}</dt>
            <dd>
              <kbd>{comboLabel(bindingOf(s.id, changedOn(settings)), isMac())}</kbd>
              <OwnerButton small onClick={() => setRecording(s.id)}>
                Change<span class="sr"> {s.label}</span>
              </OwnerButton>
            </dd>
          </div>
        ))}
      </dl>
      {Object.keys(changedOn(settings)).length > 0 && !readOnly && (
        <Button variant="link" onClick={() => void app.saveSettings(shortcutsPatch({}))}>
          Restore default keys
        </Button>
      )}

      {recording && <Record id={recording} onClose={() => setRecording(undefined)} />}
    </div>
  );
}

/** What screen reader mode does, and that each device has its own. */
export const screenReaderHint = `Terminals give a screen reader their text as lines it can read. ${deviceNote}`;
