// Loaded with --import by the test run, so that components can be rendered in
// Node: a stylesheet a component imports is an empty module (Vite handles the
// real ones), and the xterm packages, which are CommonJS with no named exports
// Node can see, are given the names the code imports from them.
import { registerHooks } from "node:module";
import { fileURLToPath } from "node:url";

const named = {
  "@xterm/xterm": ["Terminal"],
  "@xterm/addon-fit": ["FitAddon"],
  "@xterm/addon-search": ["SearchAddon"],
};

const module = (source) => "data:text/javascript," + encodeURIComponent(source);

registerHooks({
  resolve(specifier, context, next) {
    if (/\.css(\?.*)?$/.test(specifier)) return { url: module("export default {};"), shortCircuit: true };
    const names = named[specifier];
    if (names) {
      const path = JSON.stringify(fileURLToPath(next(specifier, context).url));
      const source = [
        `import { createRequire } from "node:module";`,
        `const m = createRequire(${path})(${path});`,
        ...names.map((n) => `export const ${n} = m.${n};`),
        `export default m;`,
      ].join("\n");
      return { url: module(source), shortCircuit: true };
    }
    return next(specifier, context);
  },
});
