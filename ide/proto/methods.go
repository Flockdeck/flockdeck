package proto

// Method describes one request. Params and Result are zero values of the types
// carried.
type Method struct {
	Name   string
	Need   Role
	Params any
	Result any
}

func owner(name string, params, result any) Method { return Method{name, RoleOwner, params, result} }
func watch(name string, params, result any) Method { return Method{name, RoleWatch, params, result} }

// Methods is every method there is, with the role it needs.
var Methods = []Method{
	watch("hello", HelloParams{}, HelloResult{}),

	watch("projects.list", Empty{}, ProjectList{}),
	owner("projects.open", ProjectOpenParams{}, Project{}),
	owner("projects.rename", RenameParams{}, Project{}),
	owner("projects.close", IDParams{}, Empty{}),
	owner("projects.closed", Empty{}, ProjectList{}),

	watch("files.tree", PathParams{}, TreeResult{}),
	watch("files.read", PathParams{}, ReadResult{}),
	watch("files.search", SearchParams{}, StreamResult{}),
	watch("files.names", CheckoutParams{}, NamesResult{}),
	watch("files.todos", CheckoutParams{}, StreamResult{}),
	owner("files.write", WriteParams{}, StreamResult{}),
	owner("files.watch", CheckoutParams{}, Empty{}),
	owner("files.create", CreateParams{}, Empty{}),
	owner("files.rename", MoveParams{}, Empty{}),
	owner("files.delete", PathParams{}, Empty{}),
	owner("files.download", PathParams{}, ReadResult{}),
	owner("files.reveal", PathParams{}, Empty{}),
	owner("files.upload", WriteParams{}, StreamResult{}),
	owner("files.replacePreview", ReplacePreviewParams{}, ReplacePreview{}),
	owner("files.replace", ReplaceParams{}, ReplaceResult{}),

	watch("history.list", PathParams{}, HistoryList{}),
	watch("history.folder", PathParams{}, HistoryFolder{}),
	watch("history.read", HistoryParams{}, ReadResult{}),
	owner("history.restore", HistoryParams{}, Empty{}),

	owner("term.open", TermOpenParams{}, Terminal{}),
	watch("term.list", ProjectParams{}, TermList{}),
	watch("term.attach", IDParams{}, TermAttachResult{}),
	owner("term.input", TermInputParams{}, Empty{}),
	owner("term.resize", TermResizeParams{}, Empty{}),
	owner("term.close", IDParams{}, Empty{}),

	watch("runs.list", ProjectParams{}, RunList{}),
	owner("runs.save", RunSaveParams{}, RunConfig{}),
	owner("runs.delete", RunParams{}, Empty{}),
	owner("runs.start", RunStartParams{}, Terminal{}),
	owner("runs.told", Empty{}, Empty{}),
	owner("debug.start", DebugStartParams{}, DebugStarted{}),
	owner("debug.stop", DebugSessionParams{}, Empty{}),
	owner("debug.continue", DebugThreadParams{}, Empty{}),
	owner("debug.next", DebugThreadParams{}, Empty{}),
	owner("debug.stepIn", DebugThreadParams{}, Empty{}),
	owner("debug.stepOut", DebugThreadParams{}, Empty{}),
	owner("debug.pause", DebugThreadParams{}, Empty{}),
	owner("debug.runTo", DebugRunToParams{}, Empty{}),
	owner("debug.threads", DebugSessionParams{}, DebugThreads{}),
	owner("debug.evaluate", DebugEvaluateParams{}, DebugVariable{}),
	owner("debug.stack", DebugThreadParams{}, DebugStack{}),
	owner("debug.scopes", DebugFrameParams{}, DebugScopes{}),
	owner("debug.variables", DebugVariablesParams{}, DebugVariables{}),
	owner("debug.status", ProjectParams{}, DebugState{}),
	owner("debug.breakpoints", ProjectParams{}, DebugBreakpoints{}),
	owner("debug.setBreakpoints", DebugSetBreakpointsParams{}, DebugBreakpoints{}),

	watch("sessions.list", Empty{}, SessionList{}),
	owner("sessions.start", SessionStartParams{}, Session{}),
	owner("sessions.preview", SessionStartParams{}, SessionPreview{}),
	owner("sessions.resume", SessionResumeParams{}, Session{}),
	owner("sessions.listEarlier", ProjectParams{}, EarlierList{}),
	owner("sessions.rename", RenameParams{}, Session{}),
	owner("sessions.restart", IDParams{}, Session{}),
	owner("sessions.end", IDParams{}, Empty{}),
	owner("sessions.attachImage", AttachImageParams{}, AttachImageResult{}),
	watch("sessions.stats", Empty{}, SessionStatsList{}),

	watch("requests.list", Empty{}, RequestList{}),
	owner("requests.answer", RequestAnswerParams{}, PendingRequest{}),

	watch("vcs.status", CheckoutParams{}, StatusResult{}),
	watch("vcs.diff", DiffParams{}, DiffResult{}),
	watch("vcs.log", LogParams{}, LogResult{}),
	watch("vcs.show", ShowParams{}, CommitDetail{}),
	watch("vcs.blame", PathParams{}, BlameResult{}),
	watch("vcs.fileAt", FileAtParams{}, FileAtResult{}),
	owner("vcs.stage", PathsParams{}, Empty{}),
	owner("vcs.revert", PathsParams{}, Empty{}),
	owner("vcs.unstage", PathsParams{}, Empty{}),
	owner("vcs.hunk", HunkParams{}, Empty{}),
	owner("vcs.commit", CommitParams{}, CommitResult{}),
	owner("vcs.lastCommit", CheckoutParams{}, LastCommit{}),
	owner("vcs.fetch", CheckoutParams{}, GitOutput{}),
	owner("vcs.pull", CheckoutParams{}, GitOutput{}),
	owner("vcs.pushPlan", CheckoutParams{}, PushPlan{}),
	owner("vcs.push", PushParams{}, GitOutput{}),
	watch("vcs.branches", ProjectParams{}, BranchList{}),
	owner("vcs.worktrees.list", ProjectParams{}, WorktreeList{}),
	owner("vcs.worktrees.create", WorktreeCreateParams{}, Worktree{}),
	owner("vcs.worktrees.remove", WorktreeRemoveParams{}, Empty{}),
	owner("vcs.worktrees.prune", ProjectParams{}, PruneResult{}),
	owner("vcs.mergePreview", CheckoutParams{}, MergeState{}),
	owner("vcs.merge", MergeParams{}, MergeResult{}),
	owner("vcs.conflicts", CheckoutParams{}, ConflictList{}),
	owner("vcs.resolve", ResolveParams{}, Empty{}),
	owner("vcs.abort", CheckoutParams{}, Empty{}),
	owner("vcs.continue", CheckoutParams{}, OperationResult{}),
	owner("vcs.refs", CheckoutParams{}, RefList{}),
	owner("vcs.switch", SwitchParams{}, Empty{}),
	owner("vcs.branchCreate", BranchCreateParams{}, Empty{}),
	owner("vcs.branchRename", BranchRenameParams{}, Empty{}),
	owner("vcs.branchDelete", BranchDeleteParams{}, Empty{}),
	owner("vcs.cherryPick", ShowParams{}, OperationResult{}),
	owner("vcs.revertCommit", ShowParams{}, OperationResult{}),
	owner("vcs.reset", ResetParams{}, Empty{}),
	owner("vcs.integrate", IntegrateParams{}, OperationResult{}),
	owner("vcs.rebase", RebaseParams{}, OperationResult{}),
	owner("vcs.stashes", CheckoutParams{}, StashList{}),
	owner("vcs.stash", StashParams{}, Empty{}),
	owner("vcs.unstash", StashIDParams{}, OperationResult{}),
	owner("vcs.stashDrop", StashIDParams{}, Empty{}),

	owner("review.comments", CheckoutParams{}, ReviewCommentList{}),
	owner("review.addComment", AddCommentParams{}, ReviewCommentList{}),
	owner("review.editComment", EditCommentParams{}, ReviewCommentList{}),
	owner("review.deleteComments", DeleteCommentsParams{}, ReviewCommentList{}),

	watch("lsp.status", CheckoutParams{}, LSPStatusResult{}),
	owner("lsp.sync", LSPSyncParams{}, LSPSyncResult{}),
	owner("lsp.close", PathParams{}, Empty{}),
	owner("lsp.hover", LSPPositionParams{}, LSPHover{}),
	owner("lsp.definition", LSPPositionParams{}, LSPLocations{}),
	owner("lsp.references", LSPPositionParams{}, LSPLocations{}),
	owner("lsp.codeActions", LSPRangeParams{}, LSPActions{}),
	owner("lsp.prepareRename", LSPPositionParams{}, LSPPrepareRename{}),
	owner("lsp.rename", LSPRenameParams{}, LSPAction{}),
	owner("lsp.signatureHelp", LSPPositionParams{}, LSPSignatureHelp{}),
	owner("lsp.inlayHints", LSPRangeParams{}, LSPInlayHints{}),
	owner("lsp.completion", LSPPositionParams{}, LSPCompletion{}),
	owner("lsp.format", LSPFormatParams{}, LSPEdits{}),
	owner("lsp.folds", PathParams{}, LSPFolds{}),
	owner("lsp.symbols", PathParams{}, LSPDocumentSymbols{}),
	owner("lsp.workspaceSymbols", LSPWorkspaceSymbolsParams{}, LSPWorkspaceSymbols{}),
	owner("lsp.restart", LSPRestartParams{}, Empty{}),

	watch("checks.get", CheckoutParams{}, ChecksState{}),
	owner("checks.allow", CheckAllowParams{}, Empty{}),
	owner("checks.run", CheckoutParams{}, Empty{}),
	watch("checks.output", CheckOutputParams{}, CheckOutput{}),

	watch("team.tree", Empty{}, TeamState{}),
	owner("team.results", IDParams{}, ResultList{}),
	owner("team.roles.list", Empty{}, RoleList{}),
	owner("team.roles.save", AgentRole{}, RoleList{}),
	owner("team.roles.delete", IDParams{}, RoleList{}),
	owner("team.approveSpawn", ApproveSpawnParams{}, Empty{}),
	owner("team.setSpawnAsk", SpawnAskParams{}, Project{}),

	watch("usage.get", Empty{}, Usage{}),
	owner("usage.setStatusLine", UsageSetParams{}, Usage{}),

	watch("devices.list", Empty{}, DeviceList{}),
	owner("devices.rename", RenameParams{}, Empty{}),
	owner("devices.setRole", SetRoleParams{}, Empty{}),
	owner("devices.revoke", IDParams{}, RevokeResult{}),
	owner("devices.startPairing", StartPairingParams{}, PairingLink{}),
	owner("devices.verify", VerifyParams{}, Empty{}),
	owner("devices.keys", IDParams{}, DeviceKeys{}),
	owner("devices.grantChallenge", GrantChallengeParams{}, GrantChallenge{}),
	owner("devices.audit", AuditParams{}, AuditList{}),
	owner("devices.auditDownload", Empty{}, StreamResult{}),

	watch("push.status", Empty{}, PushStatus{}),
	watch("push.subscribe", PushSubscribeParams{}, Empty{}),
	watch("push.unsubscribe", Empty{}, Empty{}),
	watch("push.set", PushSetParams{}, Empty{}),
	watch("push.test", IDParams{}, Empty{}),
	watch("push.showing", PushShowingParams{}, Empty{}),

	owner("remote.get", Empty{}, RemoteState{}),
	owner("remote.set", RemoteSetParams{}, RemoteState{}),
	owner("remote.retry", Empty{}, Empty{}),
	owner("remote.billingLink", BillingLinkParams{}, BillingLink{}),
	owner("remote.desktops", Empty{}, DesktopList{}),
	owner("remote.removeDesktop", RemoveDesktopParams{}, RemovedDesktop{}),
	owner("remote.joinCode", Empty{}, JoinCode{}),
	owner("remote.deleteAccount", DeleteAccountParams{}, AccountDeleted{}),

	owner("settings.get", Empty{}, Settings{}),
	owner("settings.set", SettingsPatch{}, Settings{}),
	owner("settings.setModel", ModelParams{}, Project{}),
	owner("keys.list", Empty{}, KeyList{}),
	owner("keys.set", KeySetParams{}, KeyList{}),
	owner("keys.remove", KeyParams{}, KeyList{}),
	owner("claude.status", Empty{}, ClaudeStatus{}),

	owner("host.status", Empty{}, HostStatus{}),
	owner("host.updateStatus", Empty{}, UpdateStatus{}),
	owner("host.checkUpdate", Empty{}, UpdateStatus{}),
	owner("host.install", InstallParams{}, UpdateStatus{}),
	owner("host.restart", RestartParams{}, UpdateStatus{}),
	owner("host.quit", Empty{}, Empty{}),
	owner("host.logs", Empty{}, LogTail{}),
	owner("host.logsDownload", Empty{}, StreamResult{}),
}

// Event describes one notification.
type Event struct {
	Name string
	Data any
}

// Events is every notification the host sends. Terminal output and search
// results are not events: they travel on streams.
var Events = []Event{
	{"session.changed", Session{}},
	{"session.exited", SessionExited{}},
	{"request.opened", PendingRequest{}},
	{"request.changed", PendingRequest{}},
	{"files.changed", FilesChanged{}},
	{"vcs.changed", CheckoutParams{}},
	{"lsp.status", LSPServer{}},
	{"lsp.diagnostics", LSPFileDiagnostics{}},
	{"check.changed", CheckRun{}},
	{"term.resized", TermResized{}},
	{"review.changed", CheckoutParams{}},
	{"runs.changed", ProjectParams{}},
	{"debug.state", DebugState{}},
	{"debug.breakpointsChanged", ProjectParams{}},
	{"team.changed", TeamState{}},
	{"usage.changed", Usage{}},
	{"device.changed", Device{}},
	{"settings.changed", Settings{}},
	{"host.notice", HostNotice{}},
	{"host.update", UpdateStatus{}},
}

// Types are carried by no method or event, and clients still need them.
var Types = []any{Request{}, Response{}, Notification{}, SearchHit{}, AuditEntry{}}

// Enums lists the values of each string type, for the generated TypeScript.
var Enums = []any{
	[]Code{CodeUnauthorized, CodeForbidden, CodeConflict, CodeNotFound, CodeInvalid, CodeTooLarge, CodeGit, CodeClaude, CodeUnavailable, CodeInternal},
	[]Role{RoleOwner, RoleWatch},
	[]SessionState{StateStarting, StateWorking, StateWaiting, StateIdle, StateFinished, StateUnknown, StateExited},
	[]WaitKind{WaitPermission, WaitQuestion, WaitPlan, WaitSpawn},
	[]Outcome{OutcomeOpen, OutcomeSent, OutcomeConfirmed, OutcomeDeniedSent, OutcomeAnsweredAtDesk, OutcomeExpired, OutcomeTimedOut, OutcomeUnused, OutcomeUnknown},
	[]Decision{DecisionAllow, DecisionDeny, DecisionChoice, DecisionApprovePlan, DecisionDismiss},
	[]EntryKind{KindFile, KindDir, KindSymlink},
	[]DiffSide{SideNew, SideOld},
	[]LSPState{LSPMissing, LSPStarting, LSPRunning, LSPStopped, LSPFailed},
	[]NoticeKind{NoticeOffline, NoticeUpdateReady},
	[]HunkAction{HunkStage, HunkUnstage, HunkRevert},
	[]Operation{OperationMerge, OperationCherryPick, OperationRevert, OperationRebase},
	[]ResetMode{ResetSoft, ResetMixed},
	[]RebaseAction{RebasePick, RebaseReword, RebaseSquash, RebaseFixup, RebaseDrop},
	[]AuthorKind{AuthorUnknown, AuthorYou, AuthorSession, AuthorGit},
}
