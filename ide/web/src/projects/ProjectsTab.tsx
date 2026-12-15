// Open a folder, switch, rename and close.
import { useState } from "preact/hooks";
import { FolderBrowser } from "./FolderBrowser.tsx";
import { chooseNativeFolder } from "./folders.ts";
import { desktopPost } from "../app/desktopPost.ts";
import { Button, ErrorText, Input } from "../controls/index.ts";
import { useLoad } from "../app/load.ts";
import { useAction } from "../app/action.ts";
import { useApp, useAppPick } from "../app/ctx.ts";
import { copyItem, useMenu, type MenuItem } from "../app/bits.tsx";
import type { Session } from "../../../proto/ts/proto.ts";
import { waiting } from "../sessions/model.ts";
import { raiseText } from "../devices/model.ts";
import { visible } from "../app/text.ts";
import { ClaudeBlockerBanner } from "../claude/ClaudeBlocker.tsx";
import { OwnerButton } from "../app/owner.tsx";
import { beside, refocusWhenGone } from "../controls/opener.ts";

/**
 * For a button whose row goes once it has done its work, as Close and Reopen
 * do: the focus moves to the nearest control left, not the top of the page.
 */
function focusNearOnceGone(): void {
  const from = document.activeElement;
  if (from instanceof HTMLElement && from !== document.body) refocusWhenGone(from, ...beside(from));
}

/** A field for a folder's path, and Open. The phone's Start uses it too. */
export function OpenFolder(p: { label: string }) {
  const app = useApp();
  useAppPick("conn");
  const [path, setPath] = useState("");
  const opening = useAction();
  const submit = async (e: Event) => {
    e.preventDefault();
    if (!path.trim()) return;
    await opening.run(async () => {
      const failed = await app.openProject(path);
      if (failed) throw new Error(failed);
      // The list shows it now, and the field is ready for the next one.
      setPath("");
    });
  };
  const why = app.whyReadOnly ?? (path.trim() ? undefined : "Enter a folder path");
  const [browsing, setBrowsing] = useState(false);
  // The desktop app's own dialog, or the host's folders when there is none
  // or it could not open.
  const choose = async () => {
    const post = desktopPost();
    const picked = post && (await chooseNativeFolder(post));
    if (picked?.path) setPath(picked.path);
    else if (!picked || picked.error) setBrowsing(true);
  };
  return (
    <>
      <form class="open-folder" onSubmit={submit}>
        <Input label={p.label} value={path} onInput={setPath} error={opening.error} disabled={app.readOnly} />
        {/* One primary action: Choose folder... until a path is typed, then Open. */}
        <Button variant={path.trim() ? undefined : "primary"} disabledReason={app.whyReadOnly} onClick={() => void choose()}>
          Choose folder...
        </Button>
        <Button submit variant={path.trim() ? "primary" : undefined} disabledReason={opening.busy ? undefined : why} busyLabel={opening.busy ? "Opening..." : undefined}>
          Open
        </Button>
      </form>
      {browsing && <FolderBrowser onChoose={(chosen) => (setPath(chosen), setBrowsing(false))} onCancel={() => setBrowsing(false)} />}
    </>
  );
}

function SessionCount({ sessions }: { sessions: Session[] }) {
  const n = waiting(sessions).length;
  return (
    <>
      {sessions.length}
      {n > 0 && (
        <>
          , <span class="is-waiting">{n} waiting</span>
        </>
      )}
    </>
  );
}

/** Where another machine is connected to, in a browser. */
export const webApp = "https://app.flockdeck.ai";

/** How many recently closed projects the tab offers to reopen. */
export const shownClosed = 10;

/** The projects closed most recently, newest first, each with Reopen. The host keeps more. */
function RecentlyClosed() {
  const app = useApp();
  const { projects } = useAppPick("projects", "conn");
  const opening = useAction<string>();
  // Read again as the list changes: a close adds one, an open takes one away.
  const closed = useLoad(() => app.transport.call("projects.closed", {}).then((r) => r.projects), [projects], { skip: app.watchOnly });
  const recent = [...(closed.value ?? [])].reverse().slice(0, shownClosed);
  if (app.watchOnly || recent.length === 0) return null;
  return (
    <section class="recently-closed">
      <h3>Recently closed</h3>
      {opening.error && <ErrorText>{opening.error}</ErrorText>}
      <table class="table">
        <tbody>
          {recent.map((x) => (
            <tr key={x.id}>
              <td>{x.name}</td>
              <td>
                <code>{visible(x.root)}</code>
              </td>
              <td class="table-actions">
                <OwnerButton
                  small
                  label={`Reopen ${x.name}`}
                  busyLabel={opening.busy === x.id ? "Opening..." : undefined}
                  onClick={() => {
                    focusNearOnceGone();
                    void opening.run(async () => {
                      const failed = await app.openProject(x.root);
                      if (failed) throw new Error(failed);
                    }, x.id);
                  }}
                >
                  Reopen
                </OwnerButton>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  );
}

export function ProjectsTab() {
  const app = useApp();
  const { projects = [], sessions = [], projectId } = useAppPick("projects", "sessions", "projectId", "conn");
  const why = app.whyReadOnly;
  const items = (x: (typeof projects)[number]): MenuItem[] => [
    { label: "Open", run: () => app.switchProject(x.id) },
    { label: "Rename...", owner: true, disabled: !!why, run: () => rename(x.id, x.name) },
    { label: "Close", owner: true, disabled: !!why, run: () => void app.closeProject(x.id) },
    copyItem("Copy path", x.root, (t) => app.say(t)),
  ];
  // The command box offers the menu of the project in hand.
  const menu = useMenu();
  menu.offer(() => {
    const x = projects.find((y) => y.id === menu.inHand());
    return x && { what: x.name, items: items(x) };
  });
  const rename = (id: string, name: string) =>
    app.store.set({ dialog: { kind: "rename", title: "Rename project", value: name, run: (n) => app.renameProject(id, n) } });
  return (
    <div class="page">
      {menu.node}
      {!app.watchOnly && <OpenFolder label="Open a folder" />}
      <table class="table">
        <thead>
          <tr>
            <th>Project</th>
            <th>Path</th>
            <th>Sessions</th>
            <th>
              <span class="sr">Actions</span>
            </th>
          </tr>
        </thead>
        <tbody onFocusIn={menu.hold}>
          {projects.map((x) => (
            <tr
              key={x.id}
              class={x.id === projectId ? "is-current" : undefined}
              data-menu-key={x.id}
              onContextMenu={(e) => menu.open(e, items(x))}
            >
              <td>
                <Button variant="link" onClick={() => app.switchProject(x.id)}>
                  {x.name}
                </Button>
              </td>
              <td>
                <code>{visible(x.root)}</code>
              </td>
              <td>
                <SessionCount sessions={sessions.filter((s) => s.projectId === x.id && s.state !== "exited")} />
              </td>
              <td class="table-actions">
                <OwnerButton small label={`Rename ${x.name}`} onClick={() => rename(x.id, x.name)}>
                  Rename...
                </OwnerButton>
                <OwnerButton
                  small
                  label={`Close ${x.name}`}
                  onClick={() => {
                    focusNearOnceGone();
                    void app.closeProject(x.id);
                  }}
                >
                  Close
                </OwnerButton>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <RecentlyClosed />
    </div>
  );
}

export function FirstOpen() {
  const app = useApp();
  useAppPick("conn");
  // Opening a folder is the Owner's: a Watch device waits for one.
  if (app.watchOnly)
    return (
      <div class="centre first-open">
        <h1>No project is open on {app.machine}</h1>
        <p class="muted">{raiseText(app.machine)}</p>
      </div>
    );
  return (
    <div class="centre first-open">
      <h1>Open a project</h1>
      <p class="muted">
        A project is a folder of code on {app.machine}, usually a git repository, and sessions work in it. Choose the folder, or type its path, such as ~/code/app.
      </p>
      <ClaudeBlockerBanner />
      <OpenFolder label="Folder path" />
      <RecentlyClosed />
      <p class="muted">
        <Button variant="link" onClick={() => void app.openPairing()}>
          Use Flockdeck from your phone
        </Button>
        : answer Claude and review changes away from {app.machine}.
      </p>
      {/* It leaves the window, so it says where it goes. */}
      <p class="muted">
        <a class="link" href={webApp} target="_blank" rel="noreferrer">
          Connect to another machine
        </a>
        : opens app.flockdeck.ai in your browser.
      </p>
    </div>
  );
}
