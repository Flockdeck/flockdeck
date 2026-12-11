// The editor and the side by side comparison, which load CodeMirror the first
// time a file or a comparison opens.
import { lazy } from "../app/lazy.tsx";

export const CodeEditor = lazy(() => import("./CodeEditor.tsx").then((m) => m.CodeEditor), "Opening...");
export const Compare = lazy(() => import("./Compare.tsx").then((m) => m.Compare), "Opening...");
export const MergeEditor = lazy(() => import("./MergeEditor.tsx").then((m) => m.MergeEditor), "Opening...");
export const Viewer = lazy(() => import("./Viewer.tsx").then((m) => m.Viewer), "Opening...");
