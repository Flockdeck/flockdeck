// A project's package.json scripts, Makefile targets and Go programs, offered
// as run configurations to add.
// Nothing is run from the file: a script becomes a configuration only when
// the person adds it, and the host keeps that configuration as it was shown.
import type { RunConfig } from "../../../proto/ts/proto.ts";
import type { Transport } from "../net/transport.ts";
import { readAll, HostError } from "../net/transport.ts";
import { asText } from "../files/buffers.ts";
import { whyNoTests } from "../testing/tests.ts";

/** Where an offer was found. */
export type OfferSource = "package.json" | "Makefile" | "Go";

/** A script of package.json, a Makefile target or a Go program, and the configuration it would add. */
export interface ScriptOffer {
  source: OfferSource;
  script: string;
  /** What the script runs, as package.json says. */
  body: string;
  /** The scripts the manager runs with it, by name: npm, yarn 1 and bun run pre<name> before and post<name> after. */
  around: { script: string; body: string }[];
  name: string;
  command: string;
  /** The folder of the package.json, in the checkout; "" for its top. */
  folder: string;
}

// The scripts npm runs itself around install and publish, not to be run by hand.
const lifecycle = new Set(["preinstall", "install", "postinstall", "prepare", "prepublish", "prepublishOnly", "prepack", "postpack", "preversion", "version", "postversion"]);
// A script name that is one plain word to a shell.
const plainName = /^[\w:.@/-]+$/;
// What a shell would act on, so a body with it is not one plain command.
const shellSyntax = /[|&;<>$`(){}*?[\]~\\"'\n]/;
// The largest package.json read.
const maxPackageJson = 256 << 10;

// The managers whose run also runs a script's pre and post scripts. yarn 2 and
// later do not, but are told from yarn 1 only by reading the lock file, so
// they are shown too: more shown than runs, never less.
const runsAround = new Set(["npm", "yarn", "bun"]);

/** The package manager the lock file beside package.json names. */
export function managerOf(names: readonly string[]): string {
  if (names.includes("pnpm-lock.yaml")) return "pnpm";
  if (names.includes("yarn.lock")) return "yarn";
  if (names.includes("bun.lockb") || names.includes("bun.lock")) return "bun";
  return "npm";
}

/**
 * The scripts of a package.json not already a configuration. A script the
 * test runner can run, plain node --test or vitest, is offered as its own
 * command (vitest through npx, which finds the project's own), so that it
 * runs in the test runner too; any other runs through the package manager.
 */
export function scriptOffers(packageJson: string, manager: string, runs: readonly RunConfig[], folder = ""): ScriptOffer[] {
  let scripts: unknown;
  try {
    scripts = (JSON.parse(packageJson) as { scripts?: unknown }).scripts;
  } catch {
    return [];
  }
  if (!scripts || typeof scripts !== "object") return [];
  const out: ScriptOffer[] = [];
  const all = scripts as Record<string, unknown>;
  const text = (name: string) => (typeof all[name] === "string" ? [{ script: name, body: all[name] as string }] : []);
  for (const [script, body] of Object.entries(all)) {
    if (typeof body !== "string" || lifecycle.has(script) || !plainName.test(script)) continue;
    const plain = !shellSyntax.test(body) && !/^\s*go\s/.test(body) && whyNoTests({ command: body }) === undefined;
    const command = plain ? (/^\s*vitest(\s|$)/.test(body) ? `npx ${body.trim()}` : body.trim()) : `${manager} run ${script}`;
    if (runs.some((r) => r.command === command && (r.folder ?? "") === folder)) continue;
    const around = plain || !runsAround.has(manager) ? [] : [...text(`pre${script}`), ...text(`post${script}`)];
    // A folder of repositories offers each one's scripts, named with it.
    out.push({ source: "package.json", script, body, around, name: folder ? `${script} (${folder})` : script, command, folder });
  }
  return out;
}

/**
 * The package.json scripts to offer from each of folders of the checkout (its
 * top, or in a folder of repositories each repository's), or none when they
 * have none.
 */
export async function loadScriptOffers(transport: Transport, ref: { projectId: string; checkout: string }, runs: readonly RunConfig[], folders: readonly string[] = [""]): Promise<ScriptOffer[]> {
  const each = await Promise.all([...folders.map((folder) => offersIn(transport, ref, runs, folder)), goOffersIn(transport, ref, runs)]);
  return each.flat();
}

type Ref = { projectId: string; checkout: string };

/** A small file of the checkout as text, or undefined when it is not there or not text. */
async function readSmall(transport: Transport, ref: Ref, path: string, size: number, max: number): Promise<string | undefined> {
  if (size > max) return undefined;
  const r = await transport.call("files.read", { ...ref, path });
  return asText(await readAll(transport.stream(r.stream), r.size));
}

const notFound = (e: unknown) => e instanceof HostError && e.code === "not_found";

async function offersIn(transport: Transport, ref: Ref, runs: readonly RunConfig[], folder: string): Promise<ScriptOffer[]> {
  const inFolder = (name: string) => (folder ? `${folder}/${name}` : name);
  try {
    const top = await transport.call("files.tree", { ...ref, path: folder });
    const out: ScriptOffer[] = [];
    const pkg = top.entries.find((e) => e.name === "package.json" && e.kind === "file");
    const text = pkg && (await readSmall(transport, ref, inFolder("package.json"), pkg.size, maxPackageJson));
    if (text !== undefined) out.push(...scriptOffers(text, managerOf(top.entries.map((e) => e.name)), runs, folder));
    // make reads the first of these it finds.
    const make = ["GNUmakefile", "makefile", "Makefile"].map((n) => top.entries.find((e) => e.name === n && e.kind === "file")).find((e) => e);
    const makefile = make && (await readSmall(transport, ref, inFolder(make.name), make.size, maxMakefile));
    if (makefile !== undefined) out.push(...makeOffers(makefile, runs, folder));
    return out;
  } catch (e) {
    if (notFound(e)) return [];
    throw e;
  }
}

// The largest Makefile read, and most targets offered from one.
const maxMakefile = 256 << 10;
const maxTargets = 50;
// A target a person would type: a plain word, not a special target or a file pattern.
const makeTarget = /^([A-Za-z0-9][\w.-]*)\s*:(?![:=])/;

/**
 * The targets of a Makefile not already a configuration, each offered as
 * make with the target, with its first recipe lines. Special targets such as
 * .PHONY, pattern rules, variable assignments and targets that name a file
 * path are left out.
 */
export function makeOffers(makefile: string, runs: readonly RunConfig[], folder = ""): ScriptOffer[] {
  const out: ScriptOffer[] = [];
  const lines = makefile.replace(/\r\n/g, "\n").split("\n");
  for (const [i, line] of lines.entries()) {
    const m = makeTarget.exec(line);
    if (!m || out.length >= maxTargets) continue;
    const script = m[1]!;
    if (out.some((o) => o.script === script)) continue;
    const command = `make ${script}`;
    if (runs.some((r) => r.command === command && (r.folder ?? "") === folder)) continue;
    const recipe: string[] = [];
    for (const next of lines.slice(i + 1)) {
      if (!next.startsWith("\t")) break;
      if (recipe.length < 3) recipe.push(next.trim());
    }
    out.push({ source: "Makefile", script, body: recipe.join("; ") || line.trim(), around: [], name: folder ? `${script} (${folder})` : script, command, folder });
  }
  return out;
}

// The most main.go files read to find Go programs, and the largest read.
const maxMains = 30;
const maxMainGo = 256 << 10;

/** Whether a Go file is a program's: package main, with func main. */
export const isGoMain = (text: string): boolean => /^package\s+main\b/m.test(text) && /^func\s+main\s*\(\s*\)/m.test(text);

/**
 * The Go programs of the checkout not already a configuration: each folder
 * with a main.go of package main with func main, offered as go run . in it.
 */
async function goOffersIn(transport: Transport, ref: Ref, runs: readonly RunConfig[]): Promise<ScriptOffer[]> {
  try {
    const names = await transport.call("files.names", ref);
    const mains = names.paths.filter((p) => (p === "main.go" || p.endsWith("/main.go")) && !/(^|\/)(vendor|node_modules|testdata)\//.test(p)).slice(0, maxMains);
    const out: ScriptOffer[] = [];
    for (const path of mains) {
      const folder = path.includes("/") ? path.slice(0, path.lastIndexOf("/")) : "";
      if (runs.some((r) => /^go run (\.|\.\/)?(\s|$)/.test(r.command) && (r.folder ?? "") === folder)) continue;
      let text: string | undefined;
      try {
        text = await readSmall(transport, ref, path, 0, maxMainGo);
      } catch (e) {
        if (notFound(e)) continue;
        throw e;
      }
      if (text === undefined || !isGoMain(text)) continue;
      const name = folder ? folder.slice(folder.lastIndexOf("/") + 1) : "main";
      out.push({ source: "Go", script: name, body: path, around: [], name: folder ? name : "go run", command: "go run .", folder });
    }
    return out;
  } catch (e) {
    if (notFound(e)) return [];
    throw e;
  }
}
