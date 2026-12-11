// A project's package.json scripts, offered as run configurations to add.
// Nothing is run from the file: a script becomes a configuration only when
// the person adds it, and the host keeps that configuration as it was shown.
import type { RunConfig } from "../../../proto/ts/proto.ts";
import type { Transport } from "../net/transport.ts";
import { readAll, HostError } from "../net/transport.ts";
import { asText } from "../files/buffers.ts";
import { whyNoTests } from "../testing/tests.ts";

/** A script of package.json, and the configuration it would add. */
export interface ScriptOffer {
  script: string;
  /** What the script runs, as package.json says. */
  body: string;
  /** The scripts the manager runs with it, by name: npm, yarn 1 and bun run pre<name> before and post<name> after. */
  around: { script: string; body: string }[];
  name: string;
  command: string;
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
export function scriptOffers(packageJson: string, manager: string, runs: readonly RunConfig[]): ScriptOffer[] {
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
    if (runs.some((r) => r.command === command && !r.folder)) continue;
    const around = plain || !runsAround.has(manager) ? [] : [...text(`pre${script}`), ...text(`post${script}`)];
    out.push({ script, body, around, name: script, command });
  }
  return out;
}

/** The checkout's package.json scripts to offer, or none when it has none. */
export async function loadScriptOffers(transport: Transport, ref: { projectId: string; checkout: string }, runs: readonly RunConfig[]): Promise<ScriptOffer[]> {
  const top = await transport.call("files.tree", { ...ref, path: "" });
  const pkg = top.entries.find((e) => e.name === "package.json" && e.kind === "file");
  if (!pkg || pkg.size > maxPackageJson) return [];
  try {
    const r = await transport.call("files.read", { ...ref, path: "package.json" });
    const text = asText(await readAll(transport.stream(r.stream), r.size));
    return text === undefined ? [] : scriptOffers(text, managerOf(top.entries.map((e) => e.name)), runs);
  } catch (e) {
    if (e instanceof HostError && e.code === "not_found") return [];
    throw e;
  }
}
