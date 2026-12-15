import type { ClaudeStatus, Key, Project } from "../../../../proto/ts/proto.ts";

export const usedBy = (k: Key, projects: Project[]): string => projects.find((p) => p.id === k.projectId)?.name ?? "a closed project";

export function statusText(s: ClaudeStatus): string {
  if (!s.installed) return "Not installed";
  const how = s.signedIn ? "signed in" : s.apiKey ? "an API key is set" : s.signedIn === undefined ? "sign-in unknown" : "signed out";
  return [s.version, s.needs && `too old: needs ${s.needs}`, how].filter(Boolean).join(", ");
}

export function nameError(name: string): string | undefined {
  if (name && !/^(ANTHROPIC|CLAUDE_CODE)_[A-Z0-9_]+$/.test(name)) return "Start with ANTHROPIC_ or CLAUDE_CODE_, in capitals";
  return undefined;
}
