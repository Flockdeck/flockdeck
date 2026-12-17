// The Live templates settings page: the person's templates, which the host
// keeps, to add, change and remove, and the editor's own, to read. A template
// a repository has is never one of them.
import { useEffect, useRef, useState } from "preact/hooks";
import type { LiveTemplate } from "../../../proto/ts/proto.ts";
import { useApp } from "../app/ctx.ts";
import { useStore } from "../app/store.ts";
import { sentence, visible } from "../app/text.ts";
import { Announce, Button, ErrorText, Input, Select, TextArea } from "../controls/index.ts";
import { builtInTemplates } from "./model.ts";
import { OwnerButton } from "../app/owner.tsx";
import { errorText } from "../app/errors.ts";
import { useOneAtATime } from "../app/action.ts";

const languages = [
  { value: "", label: "Every language" },
  { value: "go", label: "Go" },
  { value: "typescript", label: "TypeScript and JavaScript" },
  { value: "python", label: "Python" },
];
const languageName = (l: string | undefined) => languages.find((x) => x.value === (l ?? ""))!.label;

export function TemplatesSettings() {
  const app = useApp();
  const { mine, unreadable } = useStore(app.desk.templates.store);
  // The template being edited: its place in the list, or -1 for a new one.
  const [editing, setEditing] = useState<{ at: number; t: LiveTemplate }>();
  const page = useRef<HTMLDivElement>(null);
  const [said, setSaid] = useState("");
  // Where the focus goes once the list is drawn again: the Edit of the
  // template at that place, the one before it if it was the last, or New
  // template. Set when the form closes and when a template is removed.
  const [focusAfter, setFocusAfter] = useState<{ at: number; n: number }>();
  useEffect(() => {
    if (!focusAfter) return;
    const edits = [...(page.current?.querySelectorAll<HTMLButtonElement>('tbody button[aria-label^="Edit "]') ?? [])];
    const to = focusAfter.at < 0 ? undefined : edits[Math.min(focusAfter.at, edits.length - 1)];
    (to ?? page.current?.querySelector<HTMLButtonElement>(".template-new button"))?.focus();
  }, [focusAfter]);
  const refocus = (at: number) => setFocusAfter((f) => ({ at, n: (f?.n ?? 0) + 1 }));
  const remove = (at: number) =>
    void app.attempt(async () => {
      const t = mine[at]!;
      await app.desk.templates.save(mine.filter((_, i) => i !== at));
      setSaid(`Deleted ${t.abbr}.`);
      refocus(at);
    });
  return (
    <div ref={page}>
      <h3>Live templates</h3>
      <p class="muted">
        Type a template's abbreviation and press Tab to write it. Tab and Shift+Tab then move between its fields. In a template, <code>{"${1:name}"}</code> is a field with
        the text it starts with, and <code>{"${}"}</code> is where the caret ends. Your templates are kept on the machine, and one of yours comes before the editor's own.
      </p>
      {unreadable && <p class="muted">Your templates file could not be read and was moved to {unreadable}.</p>}
      {mine.length > 0 && (
        <table class="table">
          <thead>
            <tr>
              <th>Abbreviation</th>
              <th>Language</th>
              <th>Description</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {mine.map((t, i) => (
              <tr key={`${t.language}:${t.abbr}`}>
                <td>
                  <code>{t.abbr}</code>
                </td>
                <td>{languageName(t.language)}</td>
                <td>{visible(t.description ?? "")}</td>
                <td class="table-actions">
                  <OwnerButton small label={`Edit ${t.abbr}`} onClick={() => setEditing({ at: i, t })}>
                    Edit
                  </OwnerButton>
                  <OwnerButton small variant="danger" label={`Delete ${t.abbr}`} onClick={() => remove(i)}>
                    Delete
                  </OwnerButton>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {editing ? (
        <TemplateForm key={editing.at} start={editing.t} onDone={() => (setEditing(undefined), refocus(editing.at))} save={(t) => app.desk.templates.save(editing.at < 0 ? [...mine, t] : mine.map((x, i) => (i === editing.at ? t : x)))} />
      ) : (
        <div class="actions template-new">
          <OwnerButton onClick={() => setEditing({ at: -1, t: { abbr: "", language: "", body: "" } })}>
            New template
          </OwnerButton>
        </div>
      )}
      <h3>The editor's own</h3>
      <table class="table">
        <tbody>
          {builtInTemplates.map((t) => (
            <tr key={`${t.language}:${t.abbr}`}>
              <td>
                <code>{t.abbr}</code>
              </td>
              <td>{languageName(t.language)}</td>
              <td>{t.description}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <Announce text={said} />
    </div>
  );
}

function TemplateForm(p: { start: LiveTemplate; save: (t: LiveTemplate) => Promise<void>; onDone: () => void }) {
  const app = useApp();
  const [t, setT] = useState<LiveTemplate>(p.start);
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState(false);
  const once = useOneAtATime();
  const set = (patch: Partial<LiveTemplate>) => setT((x) => ({ ...x, ...patch }));
  // The form takes the focus; the page puts it back when the form closes.
  const form = useRef<HTMLFormElement>(null);
  useEffect(() => form.current?.querySelector<HTMLElement>("input")?.focus(), []);
  const submit = () =>
    once(async () => {
      setBusy(true);
      try {
        const out: LiveTemplate = { abbr: t.abbr.trim(), body: t.body, ...(t.language && { language: t.language }), ...(t.description?.trim() && { description: t.description.trim() }) };
        await p.save(out);
        p.onDone();
      } catch (e) {
        setError(sentence(errorText(e, app.machine)));
      } finally {
        setBusy(false);
      }
    });
  return (
    <form
      ref={form}
      class="template-form"
      aria-label={p.start.abbr ? `Edit ${p.start.abbr}` : "New template"}
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <Input label="Abbreviation" value={t.abbr} onInput={(abbr) => set({ abbr })} />
      <Select label="Language" value={t.language ?? ""} options={languages} onInput={(language) => set({ language })} />
      <Input label="Description" value={t.description ?? ""} onInput={(description) => set({ description })} />
      <TextArea label="Template" rows={6} value={t.body} onInput={(body) => set({ body })} />
      {error && (
        <ErrorText as="p">
          {error}
        </ErrorText>
      )}
      <div class="actions">
        <Button submit disabledReason={busy ? "Saving" : !t.abbr.trim() || !t.body.trim() ? "Give it an abbreviation and a template" : undefined}>
          Save template
        </Button>
        <Button variant="link" onClick={p.onDone}>
          Cancel
        </Button>
      </div>
    </form>
  );
}
