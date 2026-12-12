// Replace in files: preview every match of a search in the checkout, pick
// which to replace, then replace them in one step.
import { useRef, useState } from "preact/hooks";
import type { ReplacePreview, ReplacePreviewParams, ReplaceResult } from "../../../proto/ts/proto.ts";
import { MaxReplaceMatches } from "../../../proto/ts/proto.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import type { Tab } from "../app/layout.ts";
import { plural, visible } from "../app/text.ts";
import { Announce, Checkbox, ErrorText, Input, Placeholder } from "../controls/index.ts";
import { refocusWhenGone } from "../controls/opener.ts";
import { fileKey, isDirty } from "../files/buffers.ts";
import { picksOf, unsavedIn, type Unpicked } from "./picks.ts";
import { MatchText } from "./MatchText.tsx";
import { maskExample, useMask, useModes } from "./mask.ts";
import { undoReplace, undoable, undoneText, type Undone } from "./undo.ts";
import "./replace.css";
import { OwnerButton } from "../app/owner.tsx";

type Asked = Omit<ReplacePreviewParams, "projectId" | "checkout">;
/** What a replace did, and what undoing it did once asked. */
type Outcome = ReplaceResult & { unsaved: string[]; undone?: Undone; at: At };
/** The project and checkout a preview was made in, which its replace and undo keep to. */
type At = { projectId: string; checkout: string };

const foundText = (p: ReplacePreview) =>
  `${plural(p.files.reduce((n, f) => n + f.matches.length, 0), "match", "matches")} in ${plural(p.files.length, "file")}`;

const replacedText = (r: Outcome) =>
  r.replaced.length > 0 ? `Replaced ${plural(r.replaced.reduce((n, f) => n + f.count, 0), "match", "matches")} in ${plural(r.replaced.length, "file")}.` : "Nothing was replaced.";

/** What a screen reader hears once a preview or a replace is done: what the page now shows first. */
function saidText(shown: { asked: Asked; preview: ReplacePreview } | undefined, result: Outcome | undefined): string {
  if (result?.undone) {
    const left = result.undone.left.length;
    return left > 0 ? `${undoneText(result.undone)} ${plural(left, "file")} left as they are.` : undoneText(result.undone);
  }
  if (result) {
    const left = result.refused.length + result.unsaved.length;
    return left > 0 ? `${replacedText(result)} ${plural(left, "file")} left as they were.` : replacedText(result);
  }
  if (!shown) return "";
  return shown.preview.files.length > 0 ? `${foundText(shown.preview)}.` : `No matches for "${shown.asked.query}".`;
}

export function ReplaceTab({ tab }: { tab: Extract<Tab, { kind: "replace" }> }) {
  const app = useApp();
  const { projectId, checkout } = useAppPick("projectId", "checkout", "conn");
  const [query, setQuery] = useState(tab.query ?? "");
  const [replacement, setReplacement] = useState("");
  const [{ caseSensitive, wholeWord, regex }, setModes] = useModes(tab);
  const [mask, setMask] = useMask(projectId);
  const [shown, setShown] = useState<{ asked: Asked; preview: ReplacePreview; at: At }>();
  const [unpicked, setUnpicked] = useState<Unpicked>(new Set());
  const [result, setResult] = useState<Outcome>();
  const action = useAction<"preview" | "replace" | "undo">();
  const { busy, error } = action;

  const at: At = { projectId: projectId!, checkout };
  const asked: Asked = { query, replacement, caseSensitive, wholeWord, regex, mask };
  const stale = shown && JSON.stringify(shown.asked) !== JSON.stringify(asked);
  const unsaved = shown ? unsavedIn(shown.preview, (path) => {
    const b = app.buffers.get(fileKey({ ...shown.at, path }));
    return !!b && isDirty(b);
  }) : new Set<string>();
  const picks = shown ? picksOf(shown.preview, unpicked, unsaved) : [];
  const count = picks.reduce((n, p) => n + p.matches.length, 0);

  const preview = async () => {
    if (!query || busy) return;
    setResult(undefined);
    await action.run(async () => {
      setShown({ asked, at, preview: await app.transport.call("files.replacePreview", { ...at, ...asked }) });
      setUnpicked(new Set());
    }, "preview");
  };

  const outcome = useRef<HTMLDivElement>(null);
  const replace = async () => {
    if (!shown || busy) return;
    // The button goes with the preview: the focus moves to what was done.
    const from = document.activeElement;
    await action.run(async () => {
      // Where the preview was made, though the window may have moved since.
      const done = await app.transport.call("files.replace", { ...shown.at, ...shown.asked, files: picks });
      setResult({ ...done, unsaved: [...unsaved], at: shown.at });
      setShown(undefined);
      if (from) refocusWhenGone(from, () => outcome.current);
    }, "replace");
  };

  const undo = async () => {
    if (!result || result.undone || busy) return;
    const from = document.activeElement;
    await action.run(async () => {
      const undone = await undoReplace(app.transport, result.at, result.replaced);
      setResult({ ...result, undone });
      // The button goes once it has done its work.
      if (from) refocusWhenGone(from, () => outcome.current);
    }, "undo");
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
        <Input label={`File mask, such as ${maskExample} (! leaves files out)`} value={mask} onInput={setMask} disabled={!!why} />
        <div class="actions">
          <Checkbox label="Match case" checked={caseSensitive} onChange={(on) => setModes({ caseSensitive: on })} />
          <Checkbox label="Whole word" checked={wholeWord} onChange={(on) => setModes({ wholeWord: on })} />
          <Checkbox label="Regex" checked={regex} onChange={(on) => setModes({ regex: on })} />
          <span class="grow" />
          <OwnerButton submit disabledReason={query ? undefined : "Type what to find"} busyLabel={busy === "preview" ? "Finding..." : undefined}>
            Preview
          </OwnerButton>
        </div>
      </form>
      <Announce text={busy ? "" : saidText(shown, result)} />
      {error && <ErrorText>{error}</ErrorText>}
      {result && (
        <div class="replace-outcome" ref={outcome} tabIndex={-1}>
          <Done result={result} />
          {!result.undone && undoable(result.replaced) && (
            <div class="actions">
              <OwnerButton busyLabel={busy === "undo" ? "Putting back..." : undefined} onClick={() => void undo()}>
                Undo replace
              </OwnerButton>
            </div>
          )}
        </div>
      )}
      {shown && shown.preview.files.length === 0 && <Placeholder>No matches for "{shown.asked.query}".</Placeholder>}
      {shown && shown.preview.files.length > 0 && (
        <>
          <div class="actions replace-head">
            <b class="grow">{foundText(shown.preview)}</b>
            <OwnerButton
              variant="primary"
              disabledReason={stale ? "The search changed. Preview again" : count === 0 ? "No match is picked" : undefined}
              busyLabel={busy === "replace" ? "Replacing..." : undefined}
              onClick={() => void replace()}
            >
              {`Replace ${count}`}
            </OwnerButton>
          </div>
          {shown.preview.truncated && <p class="muted">Only the first {MaxReplaceMatches} matches are listed. Replace them, then preview again.</p>}
          {shown.preview.files.map((f) => {
            // not shown: an id
            const keys = f.matches.map((_, i) => `${f.path}#${i}`);
            const held = unsaved.has(f.path);
            return (
              <section class="replace-file" key={f.path}>
                <Checkbox label={visible(f.path)} checked={!held && keys.some((k) => !unpicked.has(k))} disabled={held} onChange={(on) => toggle(keys, on)} />
                {held && <span class="muted">Unsaved edits in the editor. Save or close it, then preview again.</span>}
                {f.matches.map((m, i) => (
                  <div class="replace-match" key={i}>
                    <Checkbox label={`Line ${m.line} of ${visible(f.path)}`} hideLabel checked={!held && !unpicked.has(keys[i]!)} disabled={held} onChange={(on) => toggle([keys[i]!], on)} />
                    <MatchText m={m} label={visible(f.path)} onOpen={() => app.open({ kind: "file", path: f.path, checkout: shown.at.checkout, line: m.line, col: m.col })} />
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

/** What a replace did. A screen reader hears it from the page's Announce. */
function Done({ result: r }: { result: Outcome }) {
  return (
    <>
      <b>{replacedText(r)}</b>
      {r.refused.length > 0 && (
        <>
          <span>Left as they were:</span>
          <ul>
            {r.refused.map((f) => (
              <li key={f.path}>
                {visible(f.path)}: {f.reason}
              </li>
            ))}
          </ul>
        </>
      )}
      {r.unsaved.length > 0 && (
        <>
          <span>Left as they were, with unsaved edits in the editor:</span>
          <ul>
            {r.unsaved.map((p) => (
              <li key={p}>{visible(p)}</li>
            ))}
          </ul>
        </>
      )}
      {r.undone && (
        <>
          <b>{undoneText(r.undone)}</b>
          {r.undone.left.length > 0 && (
            <>
              <span>Left as they are:</span>
              <ul>
                {r.undone.left.map((f) => (
                  <li key={f.path}>
                    {visible(f.path)}: {f.reason}
                  </li>
                ))}
              </ul>
            </>
          )}
        </>
      )}
    </>
  );
}
