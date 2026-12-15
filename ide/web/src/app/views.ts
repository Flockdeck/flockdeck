// The tab views that are not needed when the app starts. Each loads its code
// the first time it opens.
import { lazy } from "./lazy.tsx";

export const SessionBranch = lazy(() => import("../sessions/SessionBranch.tsx").then((m) => m.SessionBranch));
export const ConversationTab = lazy(() => import("../sessions/Conversation.tsx").then((m) => m.ConversationTab));
export const DiffTab = lazy(() => import("../changes/DiffTab.tsx").then((m) => m.DiffTab));
export const GitLogTab = lazy(() => import("../gitlog/GitLog.tsx").then((m) => m.GitLogTab));
export const NewFromTemplateDialog = lazy(() => import("../files/NewFromTemplate.tsx").then((m) => m.NewFromTemplateDialog));
export const NewScratchDialog = lazy(() => import("../scratch/NewScratch.tsx").then((m) => m.NewScratchDialog));
export const NewTagDialog = lazy(() => import("../gitlog/NewTag.tsx").then((m) => m.NewTagDialog));
export const PullChoiceDialog = lazy(() => import("../changes/PullChoice.tsx").then((m) => m.PullChoiceDialog));
export const PushDialog = lazy(() => import("../changes/Push.tsx").then((m) => m.PushDialog));
export const ResetDialog = lazy(() => import("../gitlog/Reset.tsx").then((m) => m.ResetDialog));
export const RebaseDialog = lazy(() => import("../gitlog/Rebase.tsx").then((m) => m.RebaseDialog));
export const StashesTab = lazy(() => import("../gitlog/Stashes.tsx").then((m) => m.StashesTab));
export const BranchesDialog = lazy(() => import("../gitlog/Branches.tsx").then((m) => m.BranchesDialog));
export const CommitTab = lazy(() => import("../gitlog/GitLog.tsx").then((m) => m.CommitTab));
export const FileHistory = lazy(() => import("../history/HistoryTab.tsx").then((m) => m.FileHistory));
export const FolderHistory = lazy(() => import("../history/HistoryTab.tsx").then((m) => m.FolderHistory));
export const CompareRefTab = lazy(() => import("../compare/CompareRefTab.tsx").then((m) => m.CompareRefTab));
export const CompareBranchesTab = lazy(() => import("../compare/CompareBranchesTab.tsx").then((m) => m.CompareBranchesTab));
export const CompareTreeTab = lazy(() => import("../compare/CompareTreeTab.tsx").then((m) => m.CompareTreeTab));
export const CompareCommitsTab = lazy(() => import("../compare/CompareTreeTab.tsx").then((m) => m.CompareCommitsTab));
export const CompareFilesTab = lazy(() => import("../compare/CompareFilesTab.tsx").then((m) => m.CompareFilesTab));
export const CompareFoldersTab = lazy(() => import("../compare/CompareFoldersTab.tsx").then((m) => m.CompareFoldersTab));
export const LineHistoryTab = lazy(() => import("../gitlog/LineHistory.tsx").then((m) => m.LineHistoryTab));
export const ExternalTab = lazy(() => import("../editor/ExternalTab.tsx").then((m) => m.ExternalTab));
export const FileAtTab = lazy(() => import("../compare/FileAtTab.tsx").then((m) => m.FileAtTab));
export const ConflictTab = lazy(() => import("../conflict/ConflictTab.tsx").then((m) => m.ConflictTab));
export const RunsTab = lazy(() => import("../runs/RunsTab.tsx").then((m) => m.RunsTab));
export const ReplaceTab = lazy(() => import("../search/Replace.tsx").then((m) => m.ReplaceTab));
export const SettingsTab = lazy(() => import("../settings/Settings.tsx").then((m) => m.SettingsTab));
export const LogTab = lazy(() => import("../settings/Help.tsx").then((m) => m.LogTab));
// Tool windows and tabs that most windows never open, or not at first.
export const DebugDock = lazy(() => import("../debug/DebugDock.tsx").then((m) => m.DebugDock));
export const TestsDock = lazy(() => import("../testing/TestsDock.tsx").then((m) => m.TestsDock));
export const ReviewTool = lazy(() => import("../review/Review.tsx").then((m) => m.ReviewTool));
export const BranchDiff = lazy(() => import("../review/Review.tsx").then((m) => m.BranchDiff));
export const MergeTab = lazy(() => import("../review/Review.tsx").then((m) => m.MergeTab));
export const StructureTool = lazy(() => import("../structure/Structure.tsx").then((m) => m.StructureTool));
export const TeamTool = lazy(() => import("../team/TeamTab.tsx").then((m) => m.TeamTool));
export const TeamTab = lazy(() => import("../team/TeamTab.tsx").then((m) => m.TeamTab));
// Dialogs only the desktop opens.
export const BreakpointDialog = lazy(() => import("../debug/BreakpointDialog.tsx").then((m) => m.BreakpointDialog));
export const EditsPreview = lazy(() => import("../editor/lsp/Preview.tsx").then((m) => m.EditsPreview));
export const HelpDialog = lazy(() => import("./HelpDialog.tsx").then((m) => m.HelpDialog));
export const NotificationsDialog = lazy(() => import("../notify/Notifications.tsx").then((m) => m.NotificationsDialog));
// Tool windows and tabs that are not open when the window first paints.
export const ChangesTool = lazy(() => import("../changes/Changes.tsx").then((m) => m.ChangesTool));
export const ResultsDock = lazy(() => import("../editor/lsp/Results.tsx").then((m) => m.ResultsDock));
export const Trees = lazy(() => import("../trees/Trees.tsx").then((m) => m.Trees));
export const NewSession = lazy(() => import("../sessions/new/NewSession.tsx").then((m) => m.NewSession));
export const WhatsNewView = lazy(() => import("../whatsnew/WhatsNew.tsx").then((m) => m.WhatsNewView));
export const NotificationSettings = lazy(() => import("../notify/Notifications.tsx").then((m) => m.NotificationSettings));
