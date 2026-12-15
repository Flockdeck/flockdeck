// The dock's Problems view: every problem the language servers have reported
// for the checkout, by file, with the severities shown picked. A click goes
// to the problem's line. Messages come from the servers, so control and
// bidirectional characters in them are shown, not obeyed.
import type { RefObject } from "preact";
import { useCallback, useMemo, useRef, useState } from "preact/hooks";
import { useRoving } from "../../app/roving.ts";
import { treeKeyDown } from "../../app/arrows.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { useSelect } from "../../app/store.ts";
import { memo } from "../../app/memo.ts";
import { plural, visible } from "../../app/text.ts";
import { Placeholder } from "../../controls/index.ts";
import { copyItem, useMenu, type MenuItem } from "../../app/bits.tsx";
import { fileKey } from "../../files/buffers.ts";
import { maxProblemsShown, problemGroups, severityOf, type Severity } from "./model.ts";
import type { LSPDiagnostic } from "../../../../proto/ts/proto.ts";
import type { FileRef } from "../../files/buffers.ts";

const names: Record<Severity, [string, string]> = { errors: ["error", "Errors"], warnings: ["warning", "Warnings"], info: ["note", "Information"] };
const marks: Record<Severity, string> = { errors: "●", warnings: "▲", info: "i" };

// Memo: the dock above redraws with every change to the language store, and
// this reads the problems itself.
export const ProblemsView = memo(function ProblemsView() {
  const app = useApp();
  const { projectId = "", checkout } = useAppPick("projectId", "checkout");
  // Only the problems: the store also holds usages, hierarchies and servers.
  const { problems, problemsShown } = useSelect(app.desk.lsp.store, (s) => ({ problems: s.problems, problemsShown: s.problemsShown }));
  const shown = useMemo(() => new Set(problemsShown), [problemsShown]);
  const { groups, counts, cut } = useMemo(() => problemGroups(problems, projectId, checkout, shown), [problems, projectId, checkout, shown]);
  const [closed, setClosed] = useState<ReadonlySet<string>>(new Set());
  // One Tab stop: the arrow keys move, Right and Left open and close a file.
  const box = useRef<HTMLUListElement>(null);
  useRoving(box, ".problems-item");
  const flip = (s: Severity) => app.desk.lsp.store.set({ problemsShown: shown.has(s) ? problemsShown.filter((x) => x !== s) : [...problemsShown, s] });
  const toggle = useCallback((key: string) => setClosed((c) => (c.has(key) ? new Set([...c].filter((k) => k !== key)) : new Set([...c, key]))), []);
  // A problem's menu: its place, and the whole of it copied, to paste into a session or a note.
  const itemsOf = (ref: FileRef, d: LSPDiagnostic): MenuItem[] => [
    { label: "Go to the problem", run: () => goTo(app, ref, d) },
    copyItem("Copy problem", problemText(ref, d), (t) => app.say(t)),
  ];
  const menu = useMenu();
  menu.offer(() => {
    const [key, i] = (menu.inHand() ?? "").split("#");
    const g = groups.find((x) => fileKey(x.ref) === key);
    const d = g?.list[Number(i)];
    return g && d && { what: visible(d.message.split("\n")[0]!), items: itemsOf(g.ref, d) };
  });
  // The same function each time, so a file's problems are not drawn again for it.
  const latest = useRef({ menu, itemsOf });
  latest.current = { menu, itemsOf };
  const openMenu = useCallback((e: Event, ref: FileRef, d: LSPDiagnostic) => latest.current.menu.open(e, latest.current.itemsOf(ref, d)), []);
  return (
    <>
      {menu.node}
      <div class="problems-filters" role="group" aria-label="Show">
        {(Object.keys(names) as Severity[]).map((s) => (
          <label key={s}>
            <input type="checkbox" checked={shown.has(s)} onChange={() => flip(s)} /> {names[s][1]} {counts[s]}
          </label>
        ))}
      </div>
      {!groups.length &&
        (counts.errors + counts.warnings + counts.info ? (
          <Placeholder action={{ label: "Show every kind", run: () => app.desk.lsp.store.set({ problemsShown: Object.keys(names) as Severity[] }) }}>No problems of the kinds shown</Placeholder>
        ) : (
          <Placeholder>No problems. The language servers report errors and warnings here.</Placeholder>
        ))}
      <ul class="problems" aria-label="Problems" ref={box} onFocusIn={menu.hold}>
        {groups.map((g) => {
          const key = fileKey(g.ref);
          return <FileProblems key={key} fileKey={key} fileRef={g.ref} list={g.list} open={!closed.has(key)} toggle={toggle} box={box} menu={openMenu} />;
        })}
      </ul>
      {cut && <p class="muted">Only the first {maxProblemsShown} problems are listed.</p>}
    </>
  );
});

/** One file's problems, redrawn only when they, or whether the file is open, change. */
const FileProblems = memo(function FileProblems(p: {
  fileKey: string;
  fileRef: FileRef;
  list: LSPDiagnostic[];
  open: boolean;
  toggle: (key: string) => void;
  box: RefObject<HTMLUListElement | null>;
  menu: (e: Event, ref: FileRef, d: LSPDiagnostic) => void;
}) {
  const app = useApp();
  const { fileKey: key, fileRef: ref, list, open, box } = p;
  const toggle = () => p.toggle(key);
  return (
    <li>
      <button
        type="button"
        class="problems-file problems-item"
        data-key={key}
        aria-expanded={open}
        onKeyDown={(e) => treeKeyDown(e, box.current, ".problems-item", { parent: true, open, toggle })}
        onClick={toggle}
      >
        <span class="muted" aria-hidden="true">{open ? "▾" : "▸"}</span> {visible(ref.path)} <span class="muted">{plural(list.length, "problem")}</span>
      </button>
      {open && (
        <ul>
          {list.map((d, i) => (
            <li key={i} data-menu-key={`${key}#${i}`} onContextMenu={(e) => p.menu(e, ref, d)}>
              <button
                type="button"
                class="lsp-row problems-item"
                // The whole message, where the row shows its first line.
                title={d.message.includes("\n") ? visible(d.message) : undefined}
                data-key={`${key}:${i}`}
                onKeyDown={(e) => treeKeyDown(e, box.current, ".problems-item", { parent: false, open: false, toggle: () => undefined })}
                onClick={() => goTo(app, ref, d)}
              >
                <span class={`problems-mark problems-${severityOf(d)}`} aria-hidden="true">
                  {marks[severityOf(d)]}
                </span>
                <span class="sr">{names[severityOf(d)][0]}: </span>
                <span>{visible(d.message.split("\n")[0]!)}</span>
                <span class="muted">
                  {d.source ? `${visible(d.source)} · ` : ""}
                  {d.range.start.line + 1}:{d.range.start.character + 1}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </li>
  );
});

const goTo = (app: { open: (t: { kind: "file"; path: string; checkout: string; line: number; col: number }) => void }, ref: FileRef, d: LSPDiagnostic) =>
  app.open({ kind: "file", path: ref.path, checkout: ref.checkout, line: d.range.start.line + 1, col: d.range.start.character + 1 });

/** A problem as copied: where it is, then the whole message, as a compiler prints it. */
// not shown: copied as it is, so what is pasted names the real file
export const problemText = (ref: FileRef, d: LSPDiagnostic): string =>
  `${ref.path}:${d.range.start.line + 1}:${d.range.start.character + 1}: ${d.source ? `${d.source}: ` : ""}${d.message}`;
