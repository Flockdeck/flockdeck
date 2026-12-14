// The form that starts a session.
import { useEffect, useRef, useState } from "preact/hooks";
import type { SessionStartParams } from "../../../../proto/ts/proto.ts";
import { useRoles } from "../../team/state.ts";
import { Banner, Button, Input, Placeholder, Segmented, Select, TextArea, ErrorText } from "../../controls/index.ts";
import { useApp, useAppPick } from "../../app/ctx.ts";
import { HostError } from "../../net/transport.ts";
import { upload } from "../actions.ts";
import { startOrAsk } from "../memory.ts";
import { branchError, checkoutName, efforts, imageTypes, models, modeHint, nextSessionBranch, notGitText, optionsLine, permissionModes, setupURL, termSize } from "../model.ts";
import { ClaudeBlockerBanner } from "../../claude/ClaudeBlocker.tsx";
import { ownerOnly } from "../../devices/model.ts";
import { RepoSelect, SetPicks, repoParam, setParam, useRepoChoice, useSetChoice } from "../../repos/RepoChoice.tsx";
import { ModelField } from "../../providers/ModelField.tsx";
import { ProviderStatusLine } from "../../providers/ProviderStatusLine.tsx";
import { limitTitle } from "../../limits/model.ts";
import { useLimits } from "../../limits/state.ts";
import { effectiveProvider, isAnthropic, providerName, providerOptions } from "../../providers/model.ts";
import { useProviders } from "../../providers/state.ts";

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
  const providers = useProviders();
  const limits = useLimits();
  const [providerId, setProviderId] = useState("");
  const role = roles.find((r) => r.id === roleId);
  // What an empty choice runs on, and what the session will run on.
  const inherited = effectiveProvider(role?.provider, app.project?.provider);
  const runsOn = effectiveProvider(providerId, inherited);
  const local = !isAnthropic(runsOn);
  // Claude's model names mean nothing to another server, and its ids nothing to Claude.
  const chooseProvider = (id: string) => {
    if (effectiveProvider(id, inherited) !== runsOn) setModel("");
    setProviderId(id);
  };
  const [mode, setMode] = useState("");
  const [effort, setEffort] = useState("");
  const [prompt, setPrompt] = useState("");
  const [images, setImages] = useState<{ name: string; path: string }[]>([]);
  const [imageProblem, setImageProblem] = useState<string>();
  const [command, setCommand] = useState<string>();
  // Why the host would refuse to start it, such as a Claude Code too old for the effort.
  const [note, setNote] = useState<string>();
  const [starting, setStarting] = useState(false);
  const [failure, setFailure] = useState<HostError>();
  const [showOutput, setShowOutput] = useState(false);
  const picker = useRef<HTMLInputElement>(null);
  const worktree = git && where === "worktree" && !p.checkout;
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

  // The host builds the command, so what is shown is what runs.
  useEffect(() => {
    if (!projectId || app.readOnly) return;
    let current = true;
    const t = setTimeout(() => {
      app.transport.call("sessions.preview", params()).then(
        (r) => current && (setCommand(r.command), setNote(r.note)),
        () => current && (setCommand(undefined), setNote(undefined)),
      );
    }, 300);
    return () => {
      current = false;
      clearTimeout(t);
    };
  }, [projectId, checkout, p.checkout, name, prompt, model, providerId, roleId, mode, effort, worktree, branch, repo, set.also.join("\n"), images, conn.status]);

  const bad = worktree ? branchError(branch, branches) : undefined;
  const why = app.whyReadOnly ?? bad;

  const start = async () => {
    if (why || starting) return;
    setStarting(true);
    setFailure(undefined);
    const go = async (startAnyway?: true) => {
      const s = await app.transport.call("sessions.start", { ...params(), startAnyway });
      // Listed first, so its tab shows it even if reading the list fails.
      app.keepSession(s);
      await app.loadSessions();
      app.close("newSession");
      app.open({ kind: "session", sessionId: s.id });
    };
    try {
      if (await startOrAsk(app, go)) setStarting(false);
    } catch (e) {
      const err = e as HostError;
      // A failed launch keeps the worktree; its output names it.
      setFailure(err);
      setStarting(false);
    }
  };

  const attach = async (files: File[]) => {
    setImageProblem(undefined);
    for (const f of files) {
      try {
        const path = await upload(app, projectId!, f);
        setImages((list) => [...list, { name: f.name, path }]);
      } catch (e) {
        setImageProblem((e as Error).message);
      }
    }
  };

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
      {!failure && <ClaudeBlockerBanner provider={local ? providerName(providers, runsOn) : ""} />}
      {!failure && !local && limits?.limited && (
        <Banner tone="warning" title={limitTitle(limits)}>
          <span>A session on Anthropic would stop at its first prompt. {providers.length > 1 ? "Choose another provider under Options, or wait." : "Add a provider in Settings to run on another model meanwhile."}</span>
        </Banner>
      )}
      {failure && (
        <Banner tone="error" title={failure.code === "claude" ? "Claude did not start" : "The session did not start"}>
          <span>{failure.message}</span>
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
        </Banner>
      )}
      {git && !p.checkout && (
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
      {status === "nogit" && !choice.repo && !p.checkout && <p class="muted hint">{notGitText}</p>}
      {worktree && <RepoSelect choice={choice} />}
      {worktree && <SetPicks choice={choice} set={set} />}
      {worktree && <Input label="Branch" value={branch} onInput={setTyped} error={branch ? bad : undefined} />}
      <TextArea label="First message" value={prompt} onInput={setPrompt} hint="Optional. Left empty, Claude starts and waits for you in its terminal." />
      {/* Closed, so a first session needs only Start; the line says what is set. */}
      <details class="new-options">
        <summary>
          Options <span class="muted">{optionsLine({ model, provider: local ? providerName(providers, runsOn) : undefined, role: role?.name, mode, effort })}</span>
        </summary>
        <Input label="Name" value={name} onInput={setName} />
        <div class="role-row">
          <Select label="Role" value={roleId} options={[{ value: "", label: "No role" }, ...roles.map((r) => ({ value: r.id, label: r.name }))]} onInput={setRole} />
          <Button small variant="link" onClick={() => app.open({ kind: "team" })}>
            Edit roles
          </Button>
        </div>
        {providers.length > 1 && (
          <Select
            label="Provider"
            value={providerId}
            options={providerOptions(providers, `${providerName(providers, inherited)} (default)`)}
            onInput={chooseProvider}
          />
        )}
        {local ? (
          <ModelField providerId={runsOn} value={model} onInput={setModel} hint={`Empty runs the model ${providerName(providers, runsOn)} is set to.`} />
        ) : (
          <Select label="Model" value={model} options={models} onInput={setModel} />
        )}
        <Select label="Permission mode" value={mode} options={permissionModes} onInput={setMode} hint={modeHint(mode)} />
        <Select label="Effort" value={effort} options={efforts} onInput={setEffort} />
      </details>
      <ProviderStatusLine provider={providers.find((x) => x.id === runsOn)} named />
      <div class="actions">
        <Button small onClick={() => picker.current?.click()}>
          Attach image
        </Button>
        {images.map((i) => (
          <span class="attachment" key={i.path}>
            {i.name}
            <button type="button" class="icon-btn" aria-label={"Remove " + i.name} onClick={() => setImages(images.filter((x) => x !== i))}>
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
            void attach(picked);
          }}
        />
      </div>
      {imageProblem && <ErrorText as="span">{imageProblem}</ErrorText>}
      {command && (
        <div class="field">
          <span class="field-label">Command</span>
          <pre class="runs">{command}</pre>
          {note && <ErrorText as="span">{note}</ErrorText>}
        </div>
      )}
      <div class="actions">
        <Button submit variant="primary" disabledReason={starting ? undefined : why} busyLabel={starting ? "Starting..." : undefined}>
          Start session
        </Button>
        <Button variant="link" onClick={() => app.startTeamWith(prompt)}>
          Start a team instead
        </Button>
        {why && <span class="muted">{why}</span>}
      </div>
    </form>
  );
}
