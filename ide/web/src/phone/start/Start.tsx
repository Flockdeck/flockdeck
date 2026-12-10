// Starting a session, or resuming one, on the phone.
import { useEffect, useRef, useState } from "preact/hooks";
import type { AgentRole, EarlierConversation } from "../../../../proto/ts/proto.ts";
import { useApp, useAppState } from "../../app/ctx.ts";
import { Button, Input, Placeholder, Segmented, Select, Switch, TextArea, ErrorText } from "../../controls/index.ts";
import { upload } from "../../sessions/actions.ts";
import { branchError, efforts, imageTypes, models, permissionModes, termSize } from "../../sessions/model.ts";
import { optionsLine, startBlocked, suggestBranch } from "./rules.ts";
import { withDetail } from "../../app/text.ts";
import { day } from "../../app/time.ts";

export function Start(p: { onStarted: (sessionId: string) => void }) {
  const app = useApp();
  const { projects = [], projectId } = useAppState();
  const [mode, setMode] = useState<"new" | "resume">("new");
  if (app.watchOnly) return <div class="phone-page">This device can only watch.</div>;
  return (
    <div class="phone-page">
      <Segmented
        label="New or resume"
        value={mode}
        onChange={setMode}
        options={[
          { value: "new", label: "New" },
          { value: "resume", label: "Resume" },
        ]}
      />
      {projects.length === 0 ? (
        <p class="muted">No project is open on {app.machine}.</p>
      ) : (
        <Select
          label="Project"
          value={projectId ?? ""}
          options={projects.map((x) => ({ value: x.id, label: x.name }))}
          onInput={(id) => app.switchProject(id)}
        />
      )}
      {/* Keyed by project: a photo belongs to the project it was sent to. */}
      {mode === "new" ? <NewForm key={projectId} onStarted={p.onStarted} /> : <Earlier key={projectId} onStarted={p.onStarted} />}
    </div>
  );
}

function NewForm(p: { onStarted: (sessionId: string) => void }) {
  const app = useApp();
  const { projectId, status } = useAppState();
  const git = typeof status === "object";
  const [prompt, setPrompt] = useState("");
  const [images, setImages] = useState<{ name: string; path: string }[]>([]);
  const [uploading, setUploading] = useState(0);
  const [imageError, setImageError] = useState<string>();
  const [model, setModel] = useState("");
  const [mode, setMode] = useState("");
  const [effort, setEffort] = useState("");
  const [role, setRole] = useState("");
  const [roles, setRoles] = useState<AgentRole[]>([]);
  const [worktree, setWorktree] = useState(true);
  const [typed, setTyped] = useState<string>();
  const [branches, setBranches] = useState<string[]>([]);
  const [starting, setStarting] = useState(false);
  const [error, setError] = useState<string>();
  const camera = useRef<HTMLInputElement>(null);
  const photos = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!projectId || !git) return;
    app.transport.call("vcs.branches", { projectId }).then(
      (r) => setBranches(r.branches),
      () => setBranches([]),
    );
  }, [projectId, git]);

  useEffect(() => {
    app.transport.call("team.roles.list", {}).then(
      (r) => setRoles(r.roles),
      () => setRoles([]),
    );
  }, []);

  const newBranch = git && worktree;
  const branch = typed ?? suggestBranch(prompt);
  const bad = newBranch ? branchError(branch, branches) : undefined;
  const blocked = startBlocked({ readOnly: app.readOnly, projectId, uploading: uploading > 0, branchError: bad });

  const attach = async (files: FileList) => {
    setImageError(undefined);
    const list = [...files];
    setUploading((n) => n + list.length);
    for (const f of list) {
      try {
        const path = await upload(app, projectId!, f);
        setImages((have) => [...have, { name: f.name, path }]);
      } catch (e) {
        setImageError((e as Error).message);
      }
      setUploading((n) => n - 1);
    }
  };

  const start = async () => {
    if (blocked || starting) return;
    setStarting(true);
    setError(undefined);
    try {
      const s = await app.transport.call("sessions.start", {
        projectId: projectId!,
        checkout: "",
        prompt: prompt || undefined,
        model: model || undefined,
        permissionMode: mode || undefined,
        effort: effort || undefined,
        roleId: role || undefined,
        newBranch: newBranch ? branch : undefined,
        images: images.length ? images.map((i) => i.path) : undefined,
        // The terminal screen sets the real size.
        ...termSize,
      });
      // Listed first, so it opens even if reading the list again fails.
      app.keepSession(s);
      await app.loadSessions();
      p.onStarted(s.id);
    } catch (e) {
      setError(withDetail(e));
      setStarting(false);
    }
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
        if (input.files?.length) void attach(input.files).then(() => (input.value = ""));
      }}
    />
  );

  return (
    <>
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
          <button type="button" aria-label={"Remove " + i.name} onClick={() => setImages(images.filter((x) => x !== i))}>
            ×
          </button>
        </div>
      ))}
      {uploading > 0 && <p class="muted" role="status">Uploading...</p>}
      {imageError && <ErrorText as="span">{imageError}</ErrorText>}
      {/* Closed, so the form fits a small screen; the line says what is set. */}
      <details class="phone-options">
        <summary>
          Options <span class="muted">{optionsLine({ model, role: roles.find((r) => r.id === role)?.name, mode, effort })}</span>
        </summary>
        <div class="phone-options-body">
          <Select label="Model" value={model} options={models} onInput={setModel} />
          {roles.length > 0 && (
            <Select label="Role" value={role} options={[{ value: "", label: "No role" }, ...roles.map((r) => ({ value: r.id, label: r.name }))]} onInput={setRole} />
          )}
          <Select label="Permission mode" value={mode} options={permissionModes} onInput={setMode} />
          <Select label="Effort" value={effort} options={efforts} onInput={setEffort} />
        </div>
      </details>
      {git && <Switch label="New worktree" checked={worktree} onChange={setWorktree} />}
      {newBranch && <Input label="Branch" value={branch} onInput={setTyped} error={branch ? bad : undefined} />}
      <Button variant="primary" busyLabel={starting ? "Starting..." : undefined} disabledReason={blocked} onClick={() => void start()}>
        Start
      </Button>
      {/* A tooltip is not seen on a touch screen. */}
      {blocked && <p class="muted">{blocked}</p>}
      {error && (
        <pre class="output is-bad" role="alert">
          {error}
        </pre>
      )}
    </>
  );
}

function Earlier(p: { onStarted: (sessionId: string) => void }) {
  const app = useApp();
  const { projectId, conn } = useAppState();
  const [list, setList] = useState<EarlierConversation[]>();
  const [busy, setBusy] = useState<string>();
  const [error, setError] = useState<string>();

  useEffect(() => {
    if (!projectId || conn.status !== "connected") return;
    app.transport.call("sessions.listEarlier", { projectId }).then(
      (r) => setList(r.conversations),
      (e: unknown) => setError(withDetail(e)),
    );
  }, [projectId, conn.status]);

  const resume = async (conversationId: string, fork = false) => {
    setBusy(conversationId);
    setError(undefined);
    try {
      const s = await app.transport.call("sessions.resume", { projectId: projectId!, conversationId, fork: fork || undefined, ...termSize });
      app.keepSession(s);
      await app.loadSessions();
      p.onStarted(s.id);
    } catch (e) {
      setError(withDetail(e));
      setBusy(undefined);
    }
  };

  if (!projectId) return null;
  return (
    <>
      {error && (
        <pre class="output is-bad" role="alert">
          {error}
        </pre>
      )}
      {!list && !error && <Placeholder>Loading...</Placeholder>}
      {list?.length === 0 && <Placeholder>No earlier conversations</Placeholder>}
      {list?.map((c) => (
        <div class="phone-earlier" key={c.conversationId}>
          <span>
            {c.title}, {day(new Date(c.updatedAt))}
          </span>
          <span class="phone-earlier-actions">
            <Button
              busyLabel={busy === c.conversationId ? "Resuming..." : undefined}
              disabledReason={app.readOnly || (busy && busy !== c.conversationId) ? "Not available now" : undefined}
              onClick={() => void resume(c.conversationId)}
            >
              Resume
            </Button>
            <Button
              variant="link"
              disabledReason={app.readOnly || busy ? "Not available now" : undefined}
              onClick={() => void resume(c.conversationId, true)}
            >
              Fork
            </Button>
          </span>
        </div>
      ))}
    </>
  );
}
