// The form that starts a session.
import { draftKey, useDraft } from "../../app/draft.ts";
import { ModeField } from "../ModeField.tsx";
import { roleHint, teamStartHint } from "../../team/model.ts";
import { useEffect, useRef, useState } from "preact/hooks";
import { useOneAtATime } from "../../app/action.ts";
import type { SessionStartParams } from "../../../../proto/ts/proto.ts";
import { roleOptions, useRoles } from "../../team/roles.ts";
import { Banner, Button, Input, Placeholder, Segmented, Select, TextArea, ErrorText, Status } from "../../controls/index.ts";
import { isMac, useApp, useAppPick } from "../../app/ctx.ts";
import { HostError } from "../../net/transport.ts";
import { useImageUploads } from "../images.ts";
import { useStartPreview } from "../preview.ts";
import { startOrAsk } from "../memory.ts";
import { branchError, canBranch, noCommitText, checkoutName, effortHint, efforts, imageTypes, nextSessionBranch, notGitText, optionsLine, setupURL, termSize } from "../model.ts";
import { ClaudeBlockerBanner } from "../../claude/ClaudeBlocker.tsx";
import { ownerOnly } from "../../devices/model.ts";
import { MakeRepo } from "../../changes/MakeRepo.tsx";

/** What Start a team instead gives. */
export const teamLine = "A team splits up a task: its lead session starts helpers, each on a branch of its own, with your approval.";
import { RepoSelect, SetPicks, repoParam, setParam, useRepoChoice, useSetChoice } from "../../repos/RepoChoice.tsx";
import { ProviderStatusLine } from "../../providers/ProviderStatusLine.tsx";
import { ProviderModelFields, useProviderChoice } from "../../providers/ProviderChoice.tsx";
import { LimitWarning } from "../../limits/LimitWarning.tsx";
import { errorText } from "../../app/errors.ts";

/**
 * Start closes the form with the focus on its button: the focus goes on to
 * the new session's terminal, where its conversation is typed, once its
 * code has loaded. Not if the focus has been put somewhere meanwhile.
 */
export function focusTerminalOf(termId: string, wait = 5000): void {
  const stop = performance.now() + wait;
  // Start, or the prompt Ctrl+Enter was pressed in, until the form has gone.
  const from = document.activeElement;
  const look = () => {
    const at = document.activeElement;
    if (at && at !== document.body && at !== from) return;
    const term = [...document.querySelectorAll<HTMLElement>("[data-terminal]")].find((e) => e.dataset.terminal === termId);
    const input = term?.querySelector<HTMLElement>("textarea.xterm-helper-textarea");
    if (input) return input.focus();
    if (performance.now() < stop) requestAnimationFrame(look);
  };
  requestAnimationFrame(look);
}

export function NewSession(p: { checkout?: string | undefined }) {
  const app = useApp();
  const { projectId, checkout, status, conn } = useAppPick("projectId", "checkout", "status", "conn", "projects");
  // In a project folder that holds repositories, which one a new worktree is of.
  const choice = useRepoChoice(!checkout && !p.checkout);
  const { repo } = choice;
  const set = useSetChoice(choice);
  const git = typeof status === "object";
  const [where, setWhere] = useState<"worktree" | "shared">("worktree");
  // Until a name is typed, the first free session-n, so Start session works at once.
  const [typed, setTyped] = useState<string>();
  const [branches, setBranches] = useState<string[]>([]);
  const [name, setName] = useState("");
  const [model, setModel] = useState("");
  const [roleId, setRole] = useState("");
  const roles = useRoles([], app.readOnly) ?? [];
  const role = roles.find((r) => r.id === roleId);
  const provider = useProviderChoice(role?.provider, () => setModel(""));
  const providerId = provider.id;
  const [mode, setMode] = useState("");
  const [effort, setEffort] = useState("");
  const [prompt, setPrompt] = useDraft(app.storage, draftKey(app.machine, `start.${projectId}`));
  const uploads = useImageUploads(projectId);
  const images = uploads.images;
  const [starting, setStarting] = useState(false);
  const [failure, setFailure] = useState<HostError>();
  const [showOutput, setShowOutput] = useState(false);
  const picker = useRef<HTMLInputElement>(null);
  const worktree = canBranch(status) && where === "worktree" && !p.checkout;
  const branch = typed ?? nextSessionBranch(branches);
  // A shared session starts in the open checkout, which can be a worktree.
  const open = checkout ? checkoutName({ checkout }) : app.project?.name;

  // Read again on reconnect: a form opened while away would check the new
  // branch's name against no branches, and offer no roles.
  useEffect(() => {
    if (!projectId || app.readOnly) return;
    let current = true;
    app.transport.call("vcs.branches", { projectId, ...repoParam(repo) }).then(
      (r) => current && setBranches(r.branches),
      () => current && setBranches([]),
    );
    return () => {
      current = false;
    };
  }, [projectId, repo, conn.status]);

  const params = (): SessionStartParams => ({
    projectId: projectId!,
    checkout: p.checkout ?? checkout,
    name: name || undefined,
    prompt: prompt || undefined,
    model: model || undefined,
    provider: providerId || undefined,
    roleId: roleId || undefined,
    permissionMode: mode || undefined,
    effort: effort || undefined,
    newBranch: worktree ? branch : undefined,
    ...(worktree ? setParam(choice, set) : {}),
    images: images.length ? images.map((i) => i.path) : undefined,
    ...termSize,
  });

  const preview = useStartPreview(projectId ? params() : undefined);

  const bad = worktree ? branchError(branch, branches) : undefined;
  // The key that starts it from anywhere in the form, said where it helps.
  const startKey = `${isMac() ? "Cmd" : "Ctrl"}+Enter`;
  // A refusal the host can tell before Start is pressed, such as a Claude Code too old for the effort.
  const why = app.whyReadOnly ?? (uploads.uploading ? "Waiting for the image to upload" : (bad ?? preview?.note));

  const once = useOneAtATime();
  const start = () =>
    once(async () => {
      if (why || starting) return;
      setStarting(true);
      setFailure(undefined);
      const go = async (startAnyway?: true) => {
        const s = await app.transport.call("sessions.start", { ...params(), startAnyway });
        // Listed first, so its tab shows it even if reading the list fails.
        app.keepSession(s);
        setPrompt("");
        await app.loadSessions();
        app.close("newSession");
        app.open({ kind: "session", sessionId: s.id });
        if (s.termId) focusTerminalOf(s.termId);
      };
      try {
        if (await startOrAsk(app, go)) setStarting(false);
      } catch (e) {
        const err = e as HostError;
        // A failed launch keeps the worktree; its output names it.
        setFailure(err);
        setStarting(false);
      }
    });

  // Starting a session, and the branches and roles the form offers, are the
  // Owner's.
  if (app.watchOnly) return <Placeholder>{ownerOnly}.</Placeholder>;
  return (
    <form
      class="page new-session"
      onSubmit={(e) => (e.preventDefault(), void start())}
      onKeyDown={(e) => {
        if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) {
          e.preventDefault();
          void start();
        }
      }}
    >
      {!failure && <ClaudeBlockerBanner provider={provider.localName ?? ""} />}
      {!failure && <LimitWarning onAnthropic={!provider.local} canChoose={provider.providers.length > 1} addWhere="Settings" />}
      {failure && (
        <Banner
          tone="error"
          title={failure.code === "claude" ? "Claude did not start" : "The session did not start"}
          actions={
            <>
              {failure.detail && (
                <Button small variant="link" onClick={() => setShowOutput(!showOutput)}>
                  {showOutput ? "Hide output" : "Show output"}
                </Button>
              )}
              {showOutput && <pre class="output">{failure.detail}</pre>}
              {failure.code === "claude" && (
                <a class="link" href={setupURL} target="_blank" rel="noreferrer">
                  How to install and sign in
                </a>
              )}
              {failure.code === "claude" && (
                <Button small variant="link" onClick={() => void app.signIn()}>
                  Sign in from here
                </Button>
              )}
            </>
          }
        >
          <span>{errorText(failure, app.machine)}</span>
        </Banner>
      )}
      {git && !canBranch(status) && !p.checkout && <p class="muted hint">{noCommitText("Changes")}</p>}
      {canBranch(status) && !p.checkout && (
        <div class="field">
          <span class="field-label">Folder</span>
          <Segmented
            label="Folder"
            value={where}
            onChange={setWhere}
            options={[
              { value: "worktree", label: "New worktree" },
              { value: "shared", label: `${open} (shared)` },
            ]}
          />
          <span class="muted hint">
            {where === "worktree" ? "Its own branch and files, so sessions do not overwrite each other." : "Works in the folder you have open."}
          </span>
        </div>
      )}
      {/* A folder that is not a repository has no branches to give a session. */}
      {/* The way on, here, where a first session is started: without it, the next session edits the same files. */}
      {status === "nogit" && !choice.repo && !p.checkout && (
        <div class="hint">
          <p class="muted">{notGitText}</p>
          <MakeRepo />
        </div>
      )}
      {worktree && <RepoSelect choice={choice} />}
      {worktree && <SetPicks choice={choice} set={set} />}
      {worktree && <Input label="Branch" value={branch} onInput={setTyped} error={branch ? bad : undefined} />}
      <TextArea label="First message" value={prompt} onInput={setPrompt} hint={`Optional. Left empty, Claude starts and waits for you in its terminal. ${startKey} starts the session.`} />
      {/* Closed, so a first session needs only Start; the line says what is set. */}
      <details class="new-options">
        <summary>
          Options <span class="muted">{optionsLine({ model, provider: provider.localName, role: role?.name, mode, effort })}</span>
        </summary>
        <Input label="Name" value={name} onInput={setName} />
        <div class="role-row">
          <Select
            label="Role"
            value={roleId}
            options={roleOptions(roles)}
            onInput={(id) => {
              setRole(id);
              // A manager works in the project folder, as Start a team starts it; its helpers get worktrees.
              if (roles.find((r) => r.id === id)?.maySpawn) setWhere("shared");
            }}
            hint={roles.find((r) => r.id === roleId)?.maySpawn ? teamStartHint : roleHint}
          />
          <Button small variant="link" onClick={() => app.open({ kind: "team" })}>
            Edit roles
          </Button>
        </div>
        <ProviderModelFields choice={provider} model={model} onModel={setModel} />
        <ModeField mode={mode} onMode={setMode} />
        <Select label="Effort" value={effort} options={efforts} onInput={setEffort} hint={effortHint} />
      </details>
      <ProviderStatusLine provider={provider.runsOnProvider} named />
      <div class="actions">
        <Button small onClick={() => picker.current?.click()}>
          Attach image
        </Button>
        {images.map((i) => (
          <span class="attachment" key={i.path}>
            {i.name}
            <button type="button" class="icon-btn" aria-label={"Remove " + i.name} onClick={() => uploads.remove(i)}>
              ×
            </button>
          </span>
        ))}
        <input
          ref={picker}
          type="file"
          hidden
          multiple
          accept={imageTypes.join(",")}
          onChange={(e) => {
            // Copied before the field is cleared, so the same file can be picked again.
            const picked = [...(e.currentTarget.files ?? [])];
            e.currentTarget.value = "";
            void uploads.attach(picked);
          }}
        />
      </div>
      <Status as="span" class="muted" text={uploads.uploading ? "Uploading..." : undefined} />
      {uploads.problem && <ErrorText as="span">{uploads.problem}</ErrorText>}
      {preview && (
        <div class="field">
          <span class="field-label">Command</span>
          <pre class="runs">{preview.command}</pre>
        </div>
      )}
      <div class="actions">
        <Button submit variant="primary" hint={startKey} disabledReason={starting ? undefined : why} busyLabel={starting ? "Starting..." : undefined}>
          Start session
        </Button>
        <Button variant="link" onClick={() => app.startTeamWith(prompt)}>
          Start a team instead
        </Button>
        {why && <span class="muted">{why}</span>}
      </div>
      {/* Where a new user first sees Start a team: what it is, in a line. */}
      <p class="muted hint">{teamLine}</p>
    </form>
  );
}
