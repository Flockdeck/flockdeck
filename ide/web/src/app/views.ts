// The tab views that are not needed when the app starts. Each loads its code
// the first time it opens.
import { lazy } from "./lazy.tsx";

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
export const CompareFilesTab = lazy(() => import("../compare/CompareFilesTab.tsx").then((m) => m.CompareFilesTab));
export const CompareFoldersTab = lazy(() => import("../compare/CompareFoldersTab.tsx").then((m) => m.CompareFoldersTab));
export const LineHistoryTab = lazy(() => import("../gitlog/LineHistory.tsx").then((m) => m.LineHistoryTab));
export const FileAtTab = lazy(() => import("../compare/FileAtTab.tsx").then((m) => m.FileAtTab));
export const ConflictTab = lazy(() => import("../conflict/ConflictTab.tsx").then((m) => m.ConflictTab));
export const RunsTab = lazy(() => import("../runs/RunsTab.tsx").then((m) => m.RunsTab));
export const ReplaceTab = lazy(() => import("../search/Replace.tsx").then((m) => m.ReplaceTab));
export const SettingsTab = lazy(() => import("../settings/Settings.tsx").then((m) => m.SettingsTab));
export const LogTab = lazy(() => import("../settings/Help.tsx").then((m) => m.LogTab));
