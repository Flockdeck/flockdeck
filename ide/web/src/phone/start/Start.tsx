// Starting a session, or resuming one, on the phone.
import { ModeField } from "../../sessions/ModeField.tsx";
import { roleHint, teamStartHint } from "../../team/model.ts";
import { useContext, useEffect, useRef, useState } from "preact/hooks";
import type { ConversationMatch, EarlierConversation, SessionStartParams } from "../../../../proto/ts/proto.ts";
import { roleOptions, useRoles } from "../../team/roles.ts";
import { useAction } from "../../app/action.ts";
import { useApp, useAppPick, useLatest } from "../../app/ctx.ts";
import { Button, Input, Placeholder, Segmented, Select, Switch, TextArea, ErrorText, Status } from "../../controls/index.ts";
import { exportTranscript, resumeOrThrow } from "../../sessions/actions.ts";
import { useImageUploads } from "../../sessions/images.ts";
import { useStartPreview } from "../../sessions/preview.ts";
import { startOrAsk } from "../../sessions/memory.ts";
import { branchError, canBranch, noCommitText, effortHint, efforts, imageTypes, nextSessionBranch, setupURL, termSize } from "../../sessions/model.ts";
import { ClaudeBlockerBanner } from "../../claude/ClaudeBlocker.tsx";
import { optionsLine, startBlocked } from "./rules.ts";
import { projectLabel, visible } from "../../app/text.ts";
import { withDetail } from "../../app/errors.ts";
import { searching, useSearch } from "../../sessions/search.ts";
import { raiseText, ownerOnly } from "../../devices/model.ts";
import { day } from "../../app/time.ts";
import { OpenFolder } from "../../projects/ProjectsTab.tsx";
import { RepoSelect, SetPicks, repoParam, setParam, useRepoChoice, useSetChoice } from "../../repos/RepoChoice.tsx";
import { draftKey, useDraft } from "../../app/draft.ts";
import { PhoneNav } from "../app/navContext.ts";
import { createNav } from "../app/nav.ts";
import { useSelect } from "../../app/store.ts";
import { ProviderModelFields, useProviderChoice } from "../../providers/ProviderChoice.tsx";
import { ProviderStatusLine } from "../../providers/ProviderStatusLine.tsx";
import { LimitWarning } from "../../limits/LimitWarning.tsx";

// Outside the phone's shell, Start has nothing asked of it.
const noNav = createNav();

export function Start(p: { onStarted: (sessionId: string) => void }) {
  const app = useApp();
  const { projects = [], projectId } = useAppPick("projects", "projectId", "conn");
  // In the phone's place, so Back from a conversation read from Earlier returns to Earlier.
  const [own] = useState(createNav);
  const nav = useContext(PhoneNav) ?? own;
  const mode = useSelect(nav, (n) => n.startMode ?? "new");
  const setMode = (startMode: "new" | "resume") => nav.set({ startMode });
  if (app.watchOnly)
    return (
      <div class="phone-page">
        <p>{ownerOnly}.</p>
        <p class="muted">{raiseText(app.machine)}</p>
      </div>
    );
  // With no project there is one thing to do: open one.
  if (projects.length === 0)
    return (
      <div class="phone-page">
        <h2>Open a project</h2>
        <p class="muted">No project is open on {app.machine}. Choose a folder of code there, or type its path, and sessions start in it.</p>
        <ClaudeBlockerBanner here={false} />
        <OpenFolder label={`Folder path on ${app.machine}`} />
      </div>
    );
  return (
    <div class="phone-page">
      {/* New says it for the provider chosen there. */}
      {mode !== "new" && <ClaudeBlockerBanner here={false} />}
      <Segmented
        label="New or earlier"
        value={mode}
        onChange={setMode}
        options={[
          { value: "new", label: "New" },
          { value: "resume", label: "Earlier" },
        ]}
      />
      <Select label="Project" value={projectId ?? ""} options={projects.map((x) => ({ value: x.id, label: projectLabel(x, projects) }))} onInput={(id) => app.switchProject(id)} />
      {/* Keyed by project: a photo belongs to the project it was sent to. */}
      {mode === "new" ? <NewForm key={projectId} onStarted={p.onStarted} /> : <Earlier key={projectId} onStarted={p.onStarted} />}
    </div>
  );
}

function NewForm(p: { onStarted: (sessionId: string) => void }) {
  const app = useApp();
  const { projectId, status } = useAppPick("projectId", "status", "conn");
  const git = typeof status === "object";
  const [prompt, setPrompt] = useDraft(app.storage, draftKey(app.machine, `start.${projectId}`));
  const uploads = useImageUploads(projectId);
  const images = uploads.images;
  const [model, setModel] = useState("");
  const [mode, setMode] = useState("");
  const [effort, setEffort] = useState("");
  const [role, setRole] = useState("");
  const roles = useRoles() ?? [];
  const provider = useProviderChoice(roles.find((r) => r.id === role)?.provider, () => setModel(""));
  const [worktree, setWorktree] = useState(true);
  // A manager works in the project folder, as Start a team on the desk starts it; its helpers get worktrees.
  const chooseRole = (id: string) => {
    setRole(id);
    if (roles.find((r) => r.id === id)?.maySpawn) setWorktree(false);
  };
  // The role Team's Start a team asked for, chosen once the roles are read.
  const nav = useContext(PhoneNav);
  const askedRole = useSelect(nav ?? noNav, (n) => n.startRole);
  useEffect(() => {
    if (!askedRole || !roles.some((r) => r.id === askedRole)) return;
    chooseRole(askedRole);
    nav?.set({ startRole: undefined });
  }, [askedRole, roles.length]);
  const [typed, setTyped] = useState<string>();
  const [branches, setBranches] = useState<string[]>([]);
  // In a project folder that holds repositories, which one a new worktree is of.
  const choice = useRepoChoice();
  const { repo } = choice;
  const set = useSetChoice(choice);
  const starting = useAction((e) => withDetail(e, app.machine));
  const camera = useRef<HTMLInputElement>(null);
  const photos = useRef<HTMLInputElement>(null);

  // A repository picked while the last one's branches are on their way: those
  // must not land after its own.
  const branchesOf = useLatest();
  useEffect(() => {
    if (!projectId || !git) return;
    const wanted = branchesOf();
    app.transport.call("vcs.branches", { projectId, ...repoParam(repo) }).then(
      (r) => wanted() && setBranches(r.branches),
      () => wanted() && setBranches([]),
    );
  }, [projectId, git, repo]);

  const newBranch = canBranch(status) && worktree;
  const branch = typed ?? nextSessionBranch(branches);
  const bad = newBranch ? branchError(branch, branches) : undefined;
  const params = (): SessionStartParams => ({
    projectId: projectId!,
    checkout: "",
    prompt: prompt || undefined,
    model: model || undefined,
    provider: provider.id || undefined,
    permissionMode: mode || undefined,
    effort: effort || undefined,
    roleId: role || undefined,
    newBranch: newBranch ? branch : undefined,
    ...(newBranch ? setParam(choice, set) : {}),
    images: images.length ? images.map((i) => i.path) : undefined,
    // The terminal screen sets the real size.
    ...termSize,
  });
  const preview = useStartPreview(projectId ? params() : undefined);
  const blocked = startBlocked({ readOnly: app.readOnly, projectId, uploading: uploads.uploading, branchError: bad, refused: preview?.note });

  const start = () => {
    if (blocked || starting.busy) return;
    void starting.run(async () => {
      await startOrAsk(app, async (startAnyway) => {
        const s = await app.transport.call("sessions.start", { ...params(), startAnyway });
        // Listed first, so it opens even if reading the list again fails.
        app.keepSession(s);
        setPrompt("");
        await app.loadSessions();
        p.onStarted(s.id);
      });
    });
  };

  const picker = (ref: typeof camera, capture: boolean) => (
    <input
      ref={ref}
      type="file"
      hidden
      multiple={!capture}
      capture={capture ? "environment" : undefined}
      accept={imageTypes.join(",")}
      onChange={(e) => {
        const input = e.currentTarget;
        if (input.files?.length) void uploads.attach([...input.files]).then(() => (input.value = ""));
      }}
    />
  );

  return (
    <>
      <ClaudeBlockerBanner here={false} provider={provider.localName ?? ""} />
      <LimitWarning onAnthropic={!provider.local} canChoose={provider.providers.length > 1} addWhere="More" />
      <TextArea label="First message" value={prompt} onInput={setPrompt} />
      <div class="phone-actions">
        <Button onClick={() => camera.current?.click()}>Camera</Button>
        <Button onClick={() => photos.current?.click()}>Photos</Button>
        {picker(camera, true)}
        {picker(photos, false)}
      </div>
      {images.map((i) => (
        <div class="phone-attachment" key={i.path}>
          <span class="ellipsis">{i.name}</span>
          <button type="button" aria-label={"Remove " + i.name} onClick={() => uploads.remove(i)}>
            ×
          </button>
        </div>
      ))}
      <Status class="muted" text={uploads.uploading ? "Uploading..." : undefined} />
      {uploads.problem && <ErrorText as="span">{uploads.problem}</ErrorText>}
      {/* Closed, so the form fits a small screen; the line says what is set. */}
      <details class="phone-options">
        <summary>
          Options <span class="muted">{optionsLine({ model, provider: provider.localName, role: roles.find((r) => r.id === role)?.name, mode, effort })}</span>
        </summary>
        <div class="phone-options-body">
          <ProviderModelFields choice={provider} model={model} onModel={setModel} />
          <Select
            label="Role"
            value={role}
            options={roleOptions(roles)}
            onInput={chooseRole}
            hint={roles.length === 0 ? "Roles are made in Team on the desk." : roles.find((r) => r.id === role)?.maySpawn ? teamStartHint : roleHint}
          />
          <ModeField mode={mode} onMode={setMode} />
          <Select label="Effort" value={effort} options={efforts} onInput={setEffort} hint={effortHint} />
        </div>
      </details>
      <ProviderStatusLine provider={provider.runsOnProvider} named />
      {git && !canBranch(status) && <p class="muted hint">{noCommitText("Review")}</p>}
      {canBranch(status) && <Switch label="New worktree" checked={worktree} onChange={setWorktree} />}
      {newBranch && <RepoSelect choice={choice} />}
      {newBranch && <SetPicks choice={choice} set={set} />}
      {newBranch && <Input label="Branch" value={branch} onInput={setTyped} error={branch ? bad : undefined} />}
      {/* Kept at the bottom of the screen, where the thumb is, also with the keyboard up. */}
      <div class="phone-start-go">
        <Button variant="primary" busyLabel={starting.busy ? "Starting..." : undefined} disabledReason={blocked} onClick={start}>
          Start session
        </Button>
        {/* A tooltip is not seen on a touch screen. */}
        {blocked && <p class="muted">{blocked}</p>}
      </div>
      {starting.error && (
        <pre class="output is-bad" role="alert">
          {starting.error}
        </pre>
      )}
      {/* Claude Code missing or signed out: where the steps are. */}
      {starting.error && !app.watchOnly && /Claude Code/.test(starting.error) && (
        <div class="phone-link-line">
          <a class="btn btn-link" href={setupURL} target="_blank" rel="noreferrer">
            How to install and sign in
          </a>
        </div>
      )}
    </>
  );
}

function Earlier(p: { onStarted: (sessionId: string) => void }) {
  const app = useApp();
  const nav = useContext(PhoneNav);
  // Read over this list, which Back returns to.
  // Read from a search, it opens on the first message that says it.
  const read = (projectId: string, c: EarlierConversation) =>
    nav?.set({ tab: "start", screen: { kind: "conversation", projectId, conversationId: c.conversationId, title: c.title, ...(searching(query) && { find: query.trim() }) }, lastRead: c.conversationId });
  const { projectId, conn } = useAppPick("projectId", "conn");
  const [list, setList] = useState<EarlierConversation[]>();
  // Busy with the conversation being resumed.
  const resuming = useAction<string>((e) => withDetail(e, app.machine));
  const { busy, error } = resuming;
  const [query, setQuery] = useState("");
  const found = useSearch(projectId, query, 0);

  useEffect(() => {
    if (!projectId || conn.status !== "connected") return;
    app.transport.call("sessions.listEarlier", { projectId }).then(
      (r) => setList(r.conversations),
      // The page has one place for a failure; resuming again clears it.
      (e: unknown) => resuming.setError(withDetail(e, app.machine)),
    );
  }, [projectId, conn.status]);

  const resume = (conversationId: string, fork = false) =>
    void resuming.run(() => resumeOrThrow(app, projectId!, conversationId, fork, p.onStarted), conversationId);

  // Back from reading one: its row takes the focus, and is scrolled to.
  const shownRows = searching(query) ? found.result?.matches : list;
  useEffect(() => {
    const last = nav?.get().lastRead;
    if (!last || !shownRows) return;
    nav!.set({ lastRead: undefined });
    const row = [...document.querySelectorAll<HTMLElement>(".phone-earlier")].find((r) => r.dataset.conversation === last);
    const read = row?.querySelector<HTMLButtonElement>("button");
    read?.focus();
    read?.scrollIntoView?.({ block: "center" });
  }, [!!shownRows]);

  if (!projectId) return null;
  // A search's rows say what matched, and which session holds a conversation.
  const rows: (EarlierConversation & Partial<Pick<ConversationMatch, "snippets" | "sessionId">>)[] | undefined = searching(query) ? found.result?.matches : list;
  const failed = error ?? (searching(query) ? found.error : undefined);
  return (
    <>
      <Input label="Search conversations" query value={query} onInput={setQuery} />
      {failed && (
        <pre class="output is-bad" role="alert">
          {failed}
        </pre>
      )}
      {!rows && !failed && <Placeholder>{searching(query) ? "Searching conversations..." : "Loading earlier conversations..."}</Placeholder>}
      {rows?.length === 0 && <Placeholder action={searching(query) ? { label: "Clear search", run: () => setQuery("") } : undefined}>{searching(query) ? "No conversation says that." : "No earlier conversations."}</Placeholder>}
      {rows?.map((c) => (
        <div class="phone-earlier" key={c.conversationId} data-conversation={c.conversationId}>
          <span>
            {visible(c.title)}, {day(new Date(c.updatedAt))}
            {c.snippets?.map((s, i) => (
                <span class="muted phone-earlier-snippet" key={i}>
                  {visible(s)}
                </span>
              ))}
          </span>
          <span class="phone-earlier-actions">
          <Button variant="link" label={`Read ${visible(c.title)}`} onClick={() => read(projectId, c)}>
            Read
          </Button>
          {c.sessionId ? (
            <Button onClick={() => p.onStarted(c.sessionId!)}>Open</Button>
          ) : (
          <>
            <Button
              busyLabel={busy === c.conversationId ? "Resuming..." : undefined}
              label={`Resume ${c.title}`}
              disabledReason={app.whyReadOnly ?? (busy && busy !== c.conversationId ? "Wait until the other session has resumed" : undefined)}
              onClick={() => resume(c.conversationId)}
            >
              Resume
            </Button>
            <Button
              variant="link"
              label={`Fork ${c.title}`}
              disabledReason={app.whyReadOnly ?? (busy ? "Wait until the session has resumed" : undefined)}
              onClick={() => resume(c.conversationId, true)}
            >
              Fork
            </Button>
            <Button variant="link" label={`Export ${visible(c.title)}`} onClick={() => void exportTranscript(app, projectId, c.conversationId)}>
              Export
            </Button>
          </>
          )}
          </span>
        </div>
      ))}
    </>
  );
}
