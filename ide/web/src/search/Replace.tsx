// Replace in files: preview every match of a search in the checkout, pick
// which to replace, then replace them in one step.
import { useState } from "preact/hooks";
import type { ReplacePreview, ReplacePreviewParams, ReplaceResult } from "../../../proto/ts/proto.ts";
import { MaxReplaceMatches } from "../../../proto/ts/proto.ts";
import { useApp, useAppState } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { plural } from "../app/text.ts";
import { Button, Checkbox, ErrorText, Input, Placeholder } from "../controls/index.ts";
import { fileKey, isDirty } from "../files/buffers.ts";
import { picksOf, unsavedIn, type Unpicked } from "./picks.ts";
import "./replace.css";

type Asked = Omit<ReplacePreviewParams, "projectId" | "checkout">;

export function ReplaceTab({ tab }: { tab: Extract<Tab, { kind: "replace" }> }) {
  const app = useApp();
  const { projectId, checkout } = useAppState();
  const [query, setQuery] = useState(tab.query ?? "");
  const [replacement, setReplacement] = useState("");
  const [caseSensitive, setCase] = useState(tab.caseSensitive ?? false);
  const [wholeWord, setWholeWord] = useState(tab.wholeWord ?? false);
  const [regex, setRegex] = useState(tab.regex ?? false);
  const [shown, setShown] = useState<{ asked: Asked; preview: ReplacePreview }>();
  const [unpicked, setUnpicked] = useState<Unpicked>(new Set());
  const [result, setResult] = useState<ReplaceResult & { unsaved: string[] }>();
  const [error, setError] = useState<string>();
  const [busy, setBusy] = useState<"preview" | "replace">();

  const at = { projectId: projectId!, checkout };
  const asked: Asked = { query, replacement, caseSensitive, wholeWord, regex };
  const stale = shown && JSON.stringify(shown.asked) !== JSON.stringify(asked);
  const unsaved = shown ? unsavedIn(shown.preview, (path) => {
    const b = app.buffers.get(fileKey({ ...at, path }));
    return !!b && isDirty(b);
  }) : new Set<string>();
  const picks = shown ? picksOf(shown.preview, unpicked, unsaved) : [];
  const count = picks.reduce((n, p) => n + p.matches.length, 0);

  const preview = async () => {
    if (!query || busy) return;
    setBusy("preview");
    setError(undefined);
    setResult(undefined);
    try {
      setShown({ asked, preview: await app.transport.call("files.replacePreview", { ...at, ...asked }) });
      setUnpicked(new Set());
    } catch (e) {
      setError((e as Error).message);
    }
    setBusy(undefined);
  };

  const replace = async () => {
    if (!shown || busy) return;
    setBusy("replace");
    setError(undefined);
    try {
      const done = await app.transport.call("files.replace", { ...at, ...shown.asked, files: picks });
      setResult({ ...done, unsaved: [...unsaved] });
      setShown(undefined);
    } catch (e) {
      setError((e as Error).message);
    }
    setBusy(undefined);
  };

  const toggle = (keys: string[], on: boolean) => {
    const next = new Set(unpicked);
    for (const k of keys) on ? next.delete(k) : next.add(k);
    setUnpicked(next);
  };

  const why = app.whyReadOnly;
  return (
    <div class="page replace">
      <h2 class="page-title">Replace in files</h2>
      <form
        class="replace-form"
        onSubmit={(e) => {
          e.preventDefault();
          void preview();
        }}
      >
        <Input label="Find" value={query} onInput={setQuery} disabled={!!why} />
        <Input label={regex ? "Replace with ($1 is the first group)" : "Replace with"} value={replacement} onInput={setReplacement} disabled={!!why} />
        <div class="actions">
          <Checkbox label="Match case" checked={caseSensitive} onChange={setCase} />
          <Checkbox label="Whole word" checked={wholeWord} onChange={setWholeWord} />
          <Checkbox label="Regex" checked={regex} onChange={setRegex} />
          <span class="grow" />
          <Button submit disabledReason={why ?? (query ? undefined : "Type what to find")} busyLabel={busy === "preview" ? "Finding..." : undefined}>
            Preview
          </Button>
        </div>
      </form>
      {error && <ErrorText>{error}</ErrorText>}
      {result && <Outcome result={result} />}
      {shown && shown.preview.files.length === 0 && <Placeholder>No matches for "{shown.asked.query}".</Placeholder>}
      {shown && shown.preview.files.length > 0 && (
        <>
          <div class="actions replace-head">
            <b class="grow">
              {plural(shown.preview.files.reduce((n, f) => n + f.matches.length, 0), "match", "matches")} in {plural(shown.preview.files.length, "file")}
            </b>
            <Button
              variant="primary"
              disabledReason={why ?? (stale ? "The search changed. Preview again" : count === 0 ? "No match is picked" : undefined)}
              busyLabel={busy === "replace" ? "Replacing..." : undefined}
              onClick={() => void replace()}
            >
              {`Replace ${count}`}
            </Button>
          </div>
          {shown.preview.truncated && <p class="muted">Only the first {MaxReplaceMatches} matches are listed. Replace them, then preview again.</p>}
          {shown.preview.files.map((f) => {
            const keys = f.matches.map((_, i) => `${f.path}#${i}`);
            const held = unsaved.has(f.path);
            return (
              <section class="replace-file" key={f.path}>
                <Checkbox label={f.path} checked={!held && keys.some((k) => !unpicked.has(k))} disabled={held} onChange={(on) => toggle(keys, on)} />
                {held && <span class="muted">Unsaved edits in the editor. Save or close it, then preview again.</span>}
                {f.matches.map((m, i) => (
                  <div class="replace-match" key={i}>
                    <Checkbox label={`Line ${m.line}`} hideLabel checked={!held && !unpicked.has(keys[i]!)} disabled={held} onChange={(on) => toggle([keys[i]!], on)} />
                    <span class="replace-line muted">{m.line}</span>
                    <code class="replace-text">
                      {m.before}
                      <del>{m.text}</del>
                      <ins>{m.with}</ins>
                      {m.after}
                    </code>
                  </div>
                ))}
              </section>
            );
          })}
        </>
      )}
    </div>
  );
}

function Outcome({ result: r }: { result: ReplaceResult & { unsaved: string[] } }) {
  const matches = r.replaced.reduce((n, f) => n + f.count, 0);
  return (
    <div class="replace-outcome" role="status">
      <b>
        {r.replaced.length > 0 ? `Replaced ${plural(matches, "match", "matches")} in ${plural(r.replaced.length, "file")}.` : "Nothing was replaced."}
      </b>
      {r.refused.length > 0 && (
        <>
          <span>Left as they were:</span>
          <ul>
            {r.refused.map((f) => (
              <li key={f.path}>
                {f.path}: {f.reason}
              </li>
            ))}
          </ul>
        </>
      )}
      {r.unsaved.length > 0 && (
        <>
          <span>Left alone, with unsaved edits in the editor:</span>
          <ul>
            {r.unsaved.map((p) => (
              <li key={p}>{p}</li>
            ))}
          </ul>
        </>
      )}
    </div>
  );
}
