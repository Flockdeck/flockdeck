// The syntax of a file, loaded the first time a file of its kind opens, so the
// start of the app does not wait for every language. A view starts with what
// has already loaded and takes the rest when it arrives.
import { Compartment, type EditorState, type Extension } from "@codemirror/state";

const javascript = (options: { jsx?: boolean; typescript?: boolean }) => () =>
  import("@codemirror/lang-javascript").then((m) => m.javascript(options));

const loaders: Record<string, () => Promise<Extension>> = {
  js: javascript({}),
  mjs: javascript({}),
  cjs: javascript({}),
  jsx: javascript({ jsx: true }),
  ts: javascript({ typescript: true }),
  mts: javascript({ typescript: true }),
  cts: javascript({ typescript: true }),
  tsx: javascript({ typescript: true, jsx: true }),
  go: () => import("@codemirror/lang-go").then((m) => m.go()),
  json: () => import("@codemirror/lang-json").then((m) => m.json()),
  css: () => import("@codemirror/lang-css").then((m) => m.css()),
  html: () => import("@codemirror/lang-html").then((m) => m.html()),
  htm: () => import("@codemirror/lang-html").then((m) => m.html()),
  md: () => import("@codemirror/lang-markdown").then((m) => m.markdown()),
  markdown: () => import("@codemirror/lang-markdown").then((m) => m.markdown()),
  py: () => import("@codemirror/lang-python").then((m) => m.python()),
};

const kind = (path: string) => path.slice(path.lastIndexOf(".") + 1).toLowerCase();

const ready = new Map<string, Extension>();
const loading = new Map<string, Promise<Extension>>();

/** Where a view keeps its syntax, so it can take one that loads later. */
export const syntax = new Compartment();

/** The syntax slot for path, filled when its language has loaded before. */
export function syntaxOf(path: string): Extension {
  return syntax.of(ready.get(kind(path)) ?? []);
}

/**
 * Loads path's language, if it has one, and gives it to apply unless the state
 * already has it. A language that fails to load leaves the text plain, and the
 * next file of its kind tries again.
 */
export function loadSyntax(path: string, state: () => EditorState, apply: (language: Extension) => void): void {
  const k = kind(path);
  const load = loaders[k];
  if (!load) return;
  let p = loading.get(k);
  if (!p) {
    p = load().then((language) => (ready.set(k, language), language));
    loading.set(k, p);
    p.catch(() => loading.delete(k));
  }
  p.then((language) => syntax.get(state()) !== language && apply(language), () => {});
}
