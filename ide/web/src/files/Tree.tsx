// The file tree and its menu (new file, from a template, new folder, rename,
// copy, paste, duplicate, delete), and dragging a row to another folder to
// move it. Folders are read when they are opened and again when files change.
import type { ComponentChildren } from "preact";
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import type { Change, Entry } from "../../../proto/ts/proto.ts";
import { Button, TreeNote, TreeRow, ErrorText, Unsaved } from "../controls/index.ts";
import { Loading, copyItem, useMenu, type MenuItem } from "../app/bits.tsx";
import { ToolHeader } from "../dock/ToolHeader.tsx";
import { fileItems } from "./fileMenu.ts";
import { ignore } from "./ignore.ts";
import { applyFilePatch } from "../changes/patch.ts";
import { useApp } from "../app/ctx.ts";
import type { Controller } from "../app/controller.ts";
import { errorText } from "../app/errors.ts";
import { tabId } from "../app/layout.ts";
import { shallowEqual, useCurrent, useSelect } from "../app/store.ts";
import { coalesce, followGap } from "../app/reads.ts";
import { memo } from "../app/memo.ts";
import { changeWord } from "../changes/diff.ts";
import { RemoteContext } from "../devices/Remote.tsx";
import { download, saveToBrowser } from "./download.ts";
import { goneText, unsavedPaths } from "./buffers.ts";
import { copyName, typeTag, droppable, folderPath, nameError, renamedIn, treeCopyKey } from "./ops.ts";
import { baseOf, dirOf, join } from "./paths.ts";
import { moveEntry, unsavedUnder } from "./move.ts";
import { isMac } from "../app/ctx.ts";
import { arrowFocus, treeKey } from "../app/arrows.ts";
import { useRoving, type AllRows } from "../app/roving.ts";
import { Windowed, type WindowControl } from "../app/windowed.tsx";
import { lineKey, treeLines, type Edit, type TreeLine } from "./treerows.ts";
import { HostError } from "../net/transport.ts";
import { plural, visible } from "../app/text.ts";
import { folderMask } from "../search/mask.ts";
import { lazy } from "../app/lazy.tsx";

// Closed until opened, at the foot of the tree: its code loads after the tree is drawn.
const Scratches = lazy(() => import("../scratch/Scratches.tsx").then((m) => m.Scratches), "");

/** What a row being dragged carries, so a drop from outside the tree is not taken for one. */
const dragType = "application/x-flockdeck-path";

function NameRow(p: { depth: number; initial: string; siblings: string[]; onDone: (name?: string) => Promise<string | undefined> }) {
  const [name, setName] = useState(p.initial);
  const [error, setError] = useState<string>();
  const input = useRef<HTMLInputElement>(null);
  useEffect(() => input.current?.select(), []);
  const submit = async () => {
    if (name === p.initial) return void p.onDone();
    setError(nameError(name, p.siblings) ?? (await p.onDone(name)));
  };
  return (
    // In the tree, the row being named is one of its items.
    <div class="tree-edit" role="treeitem" aria-level={p.depth + 1} style={{ paddingLeft: `${10 + 12 * p.depth}px` }}>
      <input
        ref={input}
        class="input"
        aria-label="Name"
        aria-invalid={error ? true : undefined}
        value={name}
        onInput={(e) => setName(e.currentTarget.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter") void submit();
          else if (e.key === "Escape") void p.onDone();
          else return;
          e.preventDefault();
          e.stopPropagation();
        }}
        onBlur={() => !error && void p.onDone()}
      />
      {error && (
        <ErrorText>
          {error}
        </ErrorText>
      )}
    </div>
  );
}

/** The folders that hold a path, outermost first: a/b/c.ts is in a and a/b. */
export const foldersOf = (path: string): string[] => {
  const parts = path.split("/").slice(0, -1);
  return parts.map((_, i) => parts.slice(0, i + 1).join("/"));
};

export function FileTree() {
  const app = useApp();
  // Only what the tree shows: a caret move or a keystroke elsewhere does not
  // draw thousands of rows again.
  const { projectId, checkout, treeTick, status, projects = [], dialog } = useSelect(app.store, (s) => ({
    dialog: s.dialog,
    projectId: s.projectId,
    checkout: s.checkout,
    treeTick: s.treeTick,
    status: s.status,
    projects: s.projects,
  }));
  const unsaved = useSelect(app.buffers.store, (b) => unsavedPaths(b.all, projectId, checkout));
  const [open, setOpen] = useState<Set<string>>(new Set([""]));
  const [dirs, setDirs] = useState<Record<string, Entry[] | { error: string }>>({});
  const [truncated, setTruncated] = useState<Set<string>>(new Set());
  const [selected, setSelected] = useState<string>();
  const [edit, setEdit] = useState<Edit>();
  // What Copy took, in the checkout it was taken in.
  const [copied, setCopied] = useState<{ root: string; path: string }>();
  // What "Select for compare" picked, to compare the next file or folder with.
  const [comparing, setComparing] = useState<{ root: string; path: string; dir: boolean }>();
  const [dropAt, setDropAt] = useState<string>();
  // The command box offers the menu of the row in hand, else the folder's.
  const menu = useMenu();
  menu.offer(() => {
    const key = menu.inHand();
    const line = lines.find((l) => l.kind === "entry" && l.path === key);
    return line?.kind === "entry" ? { what: visible(line.path), items: items(line.path, line.entry) } : { what: "Files", items: items("", undefined) };
  });
  // Away from the machine a file can be taken as a download.
  const remote = useContext(RemoteContext);
  const project = app.project;
  const root = `${projectId}\n${checkout}`;

  const shown = useRef<string | undefined>(undefined);
  const tree = useRef<HTMLDivElement>(null);
  // Type-ahead searches every file listed, drawn or not.
  const everyRow = useRef<AllRows>(undefined);
  useRoving(tree, ".tree-row", everyRow);
  const load = (dir: string): Promise<void> => {
    if (!projectId) return Promise.resolve();
    return app.transport.call("files.tree", { projectId, checkout, path: dir }).then(
      (r) => {
        if (shown.current !== root) return;
        setDirs((d) => {
          const was = d[dir];
          const entries = sameEntries(Array.isArray(was) ? was : undefined, r.entries);
          return entries === was ? d : { ...d, [dir]: entries };
        });
        setTruncated((t) => {
          if (t.has(dir) === !!r.truncated) return t;
          const next = new Set(t);
          if (r.truncated) next.add(dir);
          else next.delete(dir);
          return next;
        });
      },
      (e: unknown) => {
        // The folder itself gone says so, with what to do; anything else as errorText words it.
        const text = dir === "" && e instanceof HostError && e.code === "not_found" ? goneText(checkout || project?.root || "") : errorText(e, app.machine);
        if (shown.current === root) setDirs((d) => ({ ...d, [dir]: { error: text } }));
      },
    );
  };
  // A burst of changes on disk reads the open folders once, not once a change.
  const opened = useCurrent(open);
  const reader = useCurrent(load);
  const reloads = useRef<ReturnType<typeof coalesce>>(undefined);
  useEffect(() => {
    const events = coalesce(() => Promise.all([...opened.current].map((dir) => reader.current(dir))), followGap);
    reloads.current = events;
    return events.stop;
  }, [root]);
  useEffect(() => {
    if (shown.current === root) return reloads.current?.soon();
    shown.current = root;
    setDirs({});
    setOpen(new Set([""]));
    setTruncated(new Set());
    setEdit(undefined);
    void load("");
  }, [root, treeTick]);

  // Select in Files: the file's folders are opened and read, then its row is selected.
  const asked = useSelect(app.store, (s) => s.selectInFiles);
  const focusRow = useRef<(path: string) => void>(undefined);
  const selecting = useRef<string | undefined>(undefined);
  useEffect(() => {
    if (!asked || asked.scratch) return;
    const folders = foldersOf(asked.path);
    selecting.current = asked.path;
    setOpen((o) => new Set([...o, ...folders]));
    void Promise.all(folders.filter((f) => !Array.isArray(dirs[f])).map((f) => load(f)));
  }, [asked?.n]);
  useEffect(() => {
    const path = selecting.current;
    if (!path) return;
    if (!["", ...foldersOf(path)].every((f) => Array.isArray(dirs[f]))) return;
    selecting.current = undefined;
    focusRow.current?.(path);
  });

  const rowWindow = useRef<WindowControl>(undefined);
  if (!project) return <ToolHeader title="Files" />;

  const changes = typeof status === "object" ? status.changes : [];
  const marks = new Map<string, Change>(changes.map((c) => [c.path, c]));
  const lines = open.has("") ? treeLines(dirs, open, truncated, edit) : [];

  const toggle = (dir: string) => {
    const next = new Set(open);
    if (next.delete(dir)) setOpen(next);
    else {
      setOpen(next.add(dir));
      load(dir);
    }
  };

  const siblings = (dir: string) => {
    const e = dirs[dir];
    return Array.isArray(e) ? e.map((x) => x.name) : [];
  };

  // A folder's names: as listed if it was read, otherwise read now.
  const namesIn = async (dir: string): Promise<string[]> => {
    const listed = dirs[dir];
    if (Array.isArray(listed)) return listed.map((x) => x.name);
    return (await app.transport.call("files.tree", { projectId: project!.id, checkout, path: dir })).entries.map((x) => x.name);
  };

  // A moved row is a new element, so the focus the dialog gives back to the
  // old one is lost. It goes to the moved row once that is shown and no
  // dialog is open.
  const refocus = useRef<string | undefined>(undefined);
  useEffect(() => {
    const want = refocus.current;
    if (want === undefined || dialog) return;
    const row = [...(tree.current?.querySelectorAll<HTMLElement>(".tree-row") ?? [])].find((r) => r.dataset.path === want);
    if (!row) return;
    refocus.current = undefined;
    if (document.activeElement === document.body) row.focus();
  });
  const moved = (from: string, to: string) => () => {
    refocus.current = to;
    setOpen((o) => renamedIn(o, from, to));
    load(dirOf(from));
    if (dirOf(to) !== dirOf(from)) load(dirOf(to));
    setSelected(to);
  };
  const move = (from: string, to: string) => moveEntry(app, { projectId: project!.id, checkout }, from, to, moved(from, to));

  // Moves into a folder typed as a path, as a drag onto it does.
  const askMoveTo = (from: string) =>
    app.store.set({
      dialog: {
        kind: "rename",
        title: `Move ${visible(baseOf(from))}`,
        value: dirOf(from) || "/",
        label: "Folder, as a path from the top of the project (/ is the top)",
        action: "Move",
        run: async (text) => {
          const to = folderPath(text);
          if ("error" in to) throw new Error(to.error);
          if (to.dir === dirOf(from)) return;
          if (!droppable(from, to.dir)) throw new Error("A folder cannot move into itself");
          // not shown: a path to move to
          await move(from, join(to.dir, baseOf(from)));
          if (to.dir !== "" && !open.has(to.dir)) setOpen((o) => new Set(o).add(to.dir));
        },
      },
    });

  // A copy beside the first, or in another folder; its name is free there.
  const copyTo = async (from: string, dir: string) => {
    // not shown: a path to copy to
    const to = join(dir, copyName(baseOf(from), await namesIn(dir), dir === dirOf(from)));
    await app.transport.call("files.copy", { projectId: project!.id, checkout, path: from, to });
    if (dir !== "" && !open.has(dir)) setOpen((o) => new Set(o).add(dir));
    load(dir);
    setSelected(to);
  };
  const copy = (path: string) => {
    setCopied({ root, path });
    app.say(`Copied ${path}. Paste it into a folder from the folder's menu.`);
  };
  const pasted = copied?.root === root ? copied.path : undefined;
  const paste = (dir: string) => {
    if (pasted !== undefined) void app.attempt(() => copyTo(pasted, dir));
  };
  const drop = (from: string, dir: string) => {
    setDropAt(undefined);
    // not shown: a path to move to
    if (droppable(from, dir)) void app.attempt(() => move(from, join(dir, baseOf(from))));
  };

  const fromTemplate = async (dir: string) => {
    const taken = await namesIn(dir);
    app.store.set({
      dialog: {
        kind: "newFromTemplate",
        checkout,
        dir,
        taken,
        created: (path) => {
          if (dir !== "" && !open.has(dir)) setOpen((o) => new Set(o).add(dir));
          load(dir);
          app.openFile(path);
        },
      },
    });
  };

  const done = async (name?: string): Promise<string | undefined> => {
    if (!edit || name === undefined) {
      setEdit(undefined);
      return undefined;
    }
    const base = { projectId: project.id, checkout };
    try {
      if (edit.kind === "rename") {
        // The language servers' edits, if any, are shown first; the row closes meanwhile.
        await move(edit.path, join(dirOf(edit.path), name));
      } else {
        const path = join(edit.dir, name);
        await app.transport.call("files.create", { ...base, path, kind: edit.kind });
        load(edit.dir);
        if (edit.kind === "file") app.openFile(path);
      }
      setEdit(undefined);
      return undefined;
    } catch (err) {
      return errorText(err, app.machine);
    }
  };

  const remove = (path: string, isDir: boolean) => {
    const held = unsavedUnder(app, checkout, path).length;
    const inside = dirs[path];
    const folder = Array.isArray(inside) ? `The folder and the ${plural(inside.length, "item")} in it are` : "The folder and everything in it is";
    app.store.set({
      dialog: {
        kind: "confirm",
        title: `Delete ${path}?`,
        text:
          (isDir ? `${folder} deleted from the machine. Local history keeps each text file under 1 MB in it.` : "The file is deleted from the machine. Local history keeps it if it is text under 1 MB, and Undo brings it back.") +
          (held ? " Its unsaved changes are lost." : ""),
        action: "Delete",
        busy: "Deleting...",
        danger: true,
        run: async () => {
          await app.transport.call("files.delete", { projectId: project.id, checkout, path });
          app.pathMoved(checkout, path);
          load(dirOf(path));
          await saidDeleted(app, { projectId: project.id, checkout, path }, isDir, () => load(dirOf(path)));
        },
      },
    });
  };

  const create = (kind: "file" | "dir", dir: string) => {
    if (!open.has(dir)) toggle(dir);
    setEdit({ kind, dir });
  };

  // Arrows move between rows, Right and Left open and close folders, F2 renames, Delete deletes,
  // and Ctrl+C, Ctrl+V and Ctrl+D copy, paste and duplicate.
  // The row of path, drawn first if it is scrolled away; "" is the project's own.
  const focusPath = (path: string) => {
    const find = () => [...(tree.current?.querySelectorAll<HTMLElement>(".tree-row") ?? [])].find((r) => r.dataset.path === path)?.focus();
    const index = lines.findIndex((l) => l.kind === "entry" && l.path === path);
    if (index < 0) return find();
    rowWindow.current?.reveal(index, find);
  };
  focusRow.current = focusPath;
  everyRow.current = {
    count: lines.length,
    name: (i) => {
      const l = lines[i]!;
      return l.kind === "entry" ? l.entry.name : "";
    },
    indexOf: (el) => lines.findIndex((l) => l.kind === "entry" && l.path === el.dataset.path),
    go: (i) => {
      const l = lines[i]!;
      if (l.kind === "entry") focusPath(l.path);
    },
  };

  const keyDown = (e: KeyboardEvent, path: string, entry: Entry | undefined) => {
    const dir = !entry || entry.kind === "dir";
    const clip = treeCopyKey(e, isMac());
    if (clip) {
      e.preventDefault();
      if (app.readOnly) return;
      if (clip === "paste") paste(dir ? path : dirOf(path));
      else if (entry && clip === "copy") copy(path);
      else if (entry) void app.attempt(() => copyTo(path, dirOf(path)));
      return;
    }
    const move = treeKey(e.key, { dir, expanded: open.has(path) });
    if (!move) return;
    const row = e.currentTarget as HTMLElement;
    const rows = [...(row.closest(".tool-body")?.querySelectorAll<HTMLElement>(".tree-row") ?? [])];
    e.preventDefault();
    // Moves within the files go by the list, since a long one draws only the
    // rows in sight; past its ends, to the project rows, they go by the page.
    const files = lines.flatMap((l) => (l.kind === "entry" ? [l.path] : []));
    const at = entry ? files.indexOf(path) : -1;
    if (move === "next" || move === "previous") {
      const to = files[at + (move === "next" ? 1 : -1)];
      if (entry && to !== undefined) focusPath(to);
      else if (!entry && path === "" && move === "next" && files[0] !== undefined) focusPath(files[0]);
      else arrowFocus(move === "next" ? "ArrowDown" : "ArrowUp", rows, row);
    } else if (move === "first") rows[0]?.focus();
    else if (move === "last") {
      const after = rows.at(-1);
      if (after && !after.closest("[data-row]") && after.dataset.path === undefined) after.focus();
      else if (files.length) focusPath(files.at(-1)!);
    } else if (move === "expand" || move === "collapse") toggle(path);
    else if (move === "parent") {
      if (entry) focusPath(dirOf(path));
    } else if (!entry || app.readOnly) return;
    else if (move === "rename") setEdit({ kind: "rename", path });
    else remove(path, entry.kind === "dir");
  };

  const mod = isMac() ? "Cmd" : "Ctrl";
  const picked = comparing?.root === root ? comparing : undefined;
  // A folder comparison reads up to 256 MB, so it is an Owner's.
  const compareItems = (path: string, dir: boolean): MenuItem[] => (dir && app.watchOnly ? [] : [
    {
      label: "Select for compare",
      separated: true,
      run: () => {
        setComparing({ root, path, dir });
        app.say(`Selected ${visible(path)} for compare. Pick another ${dir ? "folder" : "file"}, then Compare with ${visible(baseOf(path))}.`);
      },
    },
    ...(picked && picked.dir === dir && picked.path !== path
      ? [{ label: `Compare with ${visible(baseOf(picked.path))}`, run: () => app.open({ kind: dir ? "compareFolders" : "compareFiles", checkout, path: picked.path, with: path }) }]
      : []),
  ]);
  // Find in files, reading only the folder's files.
  const findInFolder = (dir: string): MenuItem[] => {
    const mask = folderMask(dir);
    return mask ? [{ label: "Find in folder...", run: () => app.store.set({ command: { chip: "Text in files", mask } }) }] : [];
  };
  const items = (path: string, entry: Entry | undefined): MenuItem[] => {
    const dir = !entry ? "" : entry.kind === "dir" ? path : dirOf(path);
    const disabled = app.readOnly;
    return [
      ...(entry && entry.kind !== "dir"
        ? [
            { label: "Open", run: () => app.openFile(path) },
            {
              label: "Open to the right",
              run: () => {
                app.openFile(path);
                app.split(tabId({ kind: "file", path, checkout }));
              },
            },
          ]
        : []),
      { label: "New file...", run: () => create("file", dir), disabled, separated: !!entry && entry.kind !== "dir" },
      { label: "New file from a template...", run: () => void app.attempt(() => fromTemplate(dir)), disabled },
      { label: "New folder...", run: () => create("dir", dir), disabled },
      ...(entry ? [{ label: "Copy", hint: mod + "+C", run: () => copy(path), disabled, separated: true }] : []),
      { label: pasted ? `Paste ${visible(baseOf(pasted))}` : "Paste", hint: mod + "+V", run: () => paste(dir), disabled: disabled || pasted === undefined, separated: !entry },
      ...(entry ? [{ label: "Duplicate", hint: mod + "+D", run: () => void app.attempt(() => copyTo(path, dirOf(path))), disabled }] : []),
      ...(entry
        ? [
            { label: "Rename...", run: () => setEdit({ kind: "rename", path }), disabled, separated: true },
            // What a drag does, for a touch screen, where rows are not dragged.
            { label: "Move to...", run: () => askMoveTo(path), disabled },
            { label: "Delete...", run: () => remove(path, entry.kind === "dir"), disabled, danger: true },
            ...(entry.kind === "dir" ? [copyItem("Copy path", path, (t) => app.say(t))] : []),
            { label: "Add to .gitignore", disabled, run: () => void app.attempt(() => ignore(app, { projectId: project!.id, checkout }, path, entry.kind === "dir")) },
            ...(entry.kind === "file" && /\.(patch|diff)$/i.test(path)
              ? [{ label: "Apply patch...", disabled, run: () => void app.attempt(() => applyFilePatch(app, { projectId: project!.id, checkout }, path)) }]
              : []),
          ]
        : []),
      ...(entry ? compareItems(path, entry.kind === "dir") : []),
      ...(entry && entry.kind !== "dir"
        ? fileItems(app, checkout, path, { inFiles: true })
        : [
            ...findInFolder(dir),
            { label: "Show history for this folder", run: () => app.open({ kind: "folderHistory", path: dir, checkout }) },
            { label: "Show git history", run: () => app.open({ kind: "gitLog", checkout, ...(dir && { path: dir, folder: true }) }) },
          ]),
      ...(!remote && entry
        ? [{ label: "Reveal in folder", disabled, run: () => void app.attempt(() => app.transport.call("files.reveal", { projectId: project!.id, checkout, path })) }]
        : []),
      ...(remote && entry && entry.kind !== "dir"
        ? [
            {
              label: "Download",
              disabled,
              run: () =>
                // not shown: the downloaded file's name
                void app.attempt(async () => saveToBrowser(baseOf(path), await download(app.transport, { projectId: project!.id, checkout, path }))),
            },
          ]
        : []),
    ];
  };

  // The rows' handlers, one object across redraws, so that a row whose own
  // props are the same is not drawn again.
  const on = useCurrent<LineHandlers>({
    keyDown,
    menu: (e, path, entry) => menu.open(e, items(path, entry)),
    choose: (path, isDir) => {
      setSelected(path);
      if (isDir) toggle(path);
      else app.openFile(path);
    },
    dragStart: (e, path) => {
      if (app.readOnly || !e.dataTransfer) return e.preventDefault();
      e.dataTransfer.setData(dragType, path);
      e.dataTransfer.effectAllowed = "move";
    },
    dragOver: (e, dir) => {
      if (app.readOnly || !e.dataTransfer?.types.includes(dragType)) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = "move";
      setDropAt(dir);
    },
    drop: (e, dir) => {
      const from = e.dataTransfer?.getData(dragType);
      if (!from) return;
      e.preventDefault();
      drop(from, dir);
    },
    dragEnd: () => setDropAt(undefined),
  });

  const line = (l: TreeLine): ComponentChildren => {
    if (l.kind === "loading") return <Loading key={lineKey(l)} text="Loading files..." />;
    if (l.kind === "error")
      return (
        <TreeNote key={lineKey(l)} depth={l.depth}>
          {l.text}
        </TreeNote>
      );
    if (l.kind === "truncated")
      return (
        <TreeNote key={lineKey(l)} depth={l.depth}>
          This folder has more entries than the tree lists. Search finds the others by name.
        </TreeNote>
      );
    if (l.kind === "new") return <NameRow key={lineKey(l)} depth={l.depth} initial="" siblings={siblings(l.dir)} onDone={done} />;
    if (l.kind === "rename") return <NameRow key={lineKey(l)} depth={l.depth} initial={baseOf(l.path)} siblings={siblings(l.dir)} onDone={done} />;
    const mark = marks.get(l.path);
    return (
      <FileLine
        key={l.path}
        path={l.path}
        entry={l.entry}
        depth={l.depth}
        isDir={l.isDir}
        expanded={l.expanded}
        selected={selected === l.path}
        mark={mark ? changeWord(mark) : undefined}
        conflict={!!mark?.conflict}
        unsaved={unsaved.includes(l.path)}
        dropping={dropAt === (l.isDir ? l.path : l.dir)}
        place={l.place}
        of={l.of}
        on={on}
      />
    );
  };

  return (
    <>
      <ToolHeader title="Files">
        <Button small variant="link" onClick={() => app.open({ kind: "projects" })}>
          Projects
        </Button>
      </ToolHeader>
      <div class="tool-body" role="tree" aria-label="Files" ref={tree} onFocusIn={menu.hold} onContextMenu={(e) => menu.open(e, items("", undefined))}>
        <div
          role="none"
          class={dropAt === "" ? "tree-drop" : undefined}
          onDragOver={(e) => on.current.dragOver(e, "")}
          onDragLeave={() => setDropAt(undefined)}
          onDrop={(e) => on.current.drop(e, "")}
        >
          <TreeRow depth={0} expanded={open.has("")} path="" onKeyDown={(e) => keyDown(e, "", undefined)} onClick={() => toggle("")}>
            <span class="twist" aria-hidden="true">
              {open.has("") ? "▾" : "▸"}
            </span>
            <span class="tree-name">{project.name}</span>
          </TreeRow>
        </div>
        <Windowed count={lines.length} scroller={tree} keyOf={(i) => lineKey(lines[i]!)} row={(i) => line(lines[i]!)} control={rowWindow} />
        <Scratches up={() => focusPath(lines.flatMap((l) => (l.kind === "entry" ? [l.path] : [])).at(-1) ?? "")} />
        {projects
          .filter((p) => p.id !== project.id)
          .map((p) => (
            <TreeRow key={p.id} depth={0} onClick={() => app.switchProject(p.id)}>
              <span class="twist" aria-hidden="true">
                ▸
              </span>
              <span class="tree-name">{p.name}</span>
              <span class="sr">, opens this project</span>
            </TreeRow>
          ))}
      </div>
      {menu.node}
    </>
  );
}

/**
 * A folder's entries as read again, keeping the earlier objects of those that
 * did not change, and the earlier list when none did: their rows are not drawn again.
 */
export function sameEntries(was: Entry[] | undefined, read: Entry[]): Entry[] {
  if (!was) return read;
  const old = new Map(was.map((e) => [e.name, e]));
  const kept = read.map((e) => {
    const o = old.get(e.name);
    return o && shallowEqual(o, e) ? o : e;
  });
  return kept.length === was.length && kept.every((e, i) => e === was[i]) ? was : kept;
}

interface LineHandlers {
  keyDown(e: KeyboardEvent, path: string, entry: Entry | undefined): void;
  menu(e: MouseEvent, path: string, entry: Entry): void;
  choose(path: string, isDir: boolean): void;
  dragStart(e: DragEvent, path: string): void;
  /** Over a row: dir is the folder a drop there goes into. */
  dragOver(e: DragEvent, dir: string): void;
  drop(e: DragEvent, dir: string): void;
  dragEnd(): void;
}

/** A file or folder's row. Drawn again only when its own props change. */
const FileLine = memo(function FileLine(p: {
  path: string;
  entry: Entry;
  depth: number;
  isDir: boolean;
  expanded: boolean;
  selected: boolean;
  mark: string | undefined;
  conflict: boolean;
  unsaved: boolean;
  /** A dragged row would be dropped into this row's folder. */
  dropping: boolean;
  /** Its place among its folder's entries, of how many. */
  place: number;
  of: number;
  on: { current: LineHandlers };
}) {
  const into = p.isDir ? p.path : dirOf(p.path);
  return (
    <div
      role="none"
      class={p.dropping ? "tree-drop" : undefined}
      data-menu-key={p.path}
      draggable
      onContextMenu={(e) => p.on.current.menu(e, p.path, p.entry)}
      onDragStart={(e) => p.on.current.dragStart(e, p.path)}
      onDragOver={(e) => p.on.current.dragOver(e, into)}
      onDrop={(e) => p.on.current.drop(e, into)}
      onDragEnd={() => p.on.current.dragEnd()}
    >
      <TreeRow
        depth={p.depth}
        selected={p.selected}
        expanded={p.isDir ? p.expanded : undefined}
        path={p.path}
        place={p.place}
        of={p.of}
        onKeyDown={(e) => p.on.current.keyDown(e, p.path, p.entry)}
        onClick={() => p.on.current.choose(p.path, p.isDir)}
      >
        <span class="twist" aria-hidden="true">
          {p.isDir ? (p.expanded ? "▾" : "▸") : ""}
        </span>
        {!p.isDir && (
          <span class="tree-type" aria-hidden="true">
            {typeTag(p.entry.name)}
          </span>
        )}
        <span class={p.mark ? "tree-name changed" : "tree-name"}>
          {visible(p.entry.name)}
          <Unsaved unsaved={p.unsaved} />
        </span>
        {p.mark && <span class={p.conflict ? "tree-mark conflict" : "tree-mark"}>{p.mark}</span>}
      </TreeRow>
    </div>
  );
});

/**
 * Says what was deleted and the way back that local history keeps: Undo for a
 * file it kept, which writes that version back, or Local history for a folder.
 */
async function saidDeleted(app: Controller, ref: { projectId: string; checkout: string; path: string }, isDir: boolean, reload: () => void): Promise<void> {
  const name = visible(baseOf(ref.path));
  if (isDir) return app.say(`Deleted ${name}.`, { label: "Local history", run: () => app.open({ kind: "folderHistory", path: ref.path, checkout: ref.checkout }) });
  const kept = await app.transport.call("history.list", ref).then((r) => r.entries[0], () => undefined);
  if (!kept) return app.say(`Deleted ${name}.`);
  app.say(`Deleted ${name}.`, {
    label: "Undo",
    run: () =>
      void app.attempt(async () => {
        await app.transport.call("history.restore", { ...ref, id: kept.id });
        reload();
        app.say(`${name} is back.`);
      }),
  });
}
