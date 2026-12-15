// What a card says about a pending request. Pure, so it is tested without a browser. A card shows the
// whole of what it asks to allow, or offers no Allow.
import type { PendingRequest } from "../../../../proto/ts/proto.ts";
import { visible } from "../../app/text.ts";


// A run of this many blank lines or more is collapsed.
const blanks = 3;

type Piece = { text: string } | { blank: number };

/** Text with its long runs of blank lines counted, so they cannot push the rest out of sight. */
export function pieces(text: string): Piece[] {
  const out: Piece[] = [];
  let kept: string[] = [];
  let run: string[] = [];
  const flush = () => {
    if (run.length >= blanks) {
      if (kept.length > 0) out.push({ text: kept.join("\n") });
      out.push({ blank: run.length });
      kept = [];
    } else kept.push(...run);
    run = [];
  };
  for (const line of text.split("\n")) {
    if (line.trim() === "") run.push(line);
    else {
      flush();
      kept.push(line);
    }
  }
  flush();
  if (kept.length > 0) out.push({ text: kept.join("\n") });
  return out;
}

/** How much there is to read, for text that may not fit one screen. */
export function size(text: string): string | undefined {
  const lines = text.split("\n").length;
  const long = text.length > 500 ? `, ${text.length} characters` : "";
  if (lines === 1) return long ? `1 line${long}` : undefined;
  return `${lines} lines${long}`;
}

export interface Line {
  sign: "+" | "−";
  text: string;
}

interface Part {
  label?: string;
  text?: string;
  lines?: Line[];
}

interface Choice {
  /** Sent back exactly as the host gave it. */
  value: string;
  label: string;
  description: string;
}

export interface Card {
  /** The tool and what it is about, such as "Edit src/submit.ts". */
  title: string;
  parts: Part[];
  /** Whether Allow, a choice or Approve may be offered. */
  canAllow: boolean;
  /** The parts are words to read, not code. */
  prose?: boolean;
  /** Why there is no Allow. */
  note?: string;
  question?: { text: string; choices: Choice[] };
  /** One question, with one answer: the person may type their own, as its Other takes in the terminal. */
  own?: boolean;
  /**
   * Several questions, or one with several answers: each with its choices,
   * all answered at once by a host that takes them (hostcaps' answers).
   */
  questions?: Asked[];
}

/** A question of several: its text, as Claude Code keys the answer by it, and whether it takes several choices. */
export interface Asked {
  key: string;
  text: string;
  multi: boolean;
  choices: Choice[];
}

/** How a multi-select's labels are joined in its answer, as Claude Code joins them (multiSep on the host). */
export const multiSep = ", ";

const str = (v: unknown): string | undefined => (typeof v === "string" ? v : undefined);

const signed = (sign: Line["sign"], text: string): Line[] => visible(text).split("\n").map((t) => ({ sign, text: t }));

function relative(path: string, checkout: string): string {
  const norm = (p: string) => p.replaceAll("\\", "/");
  const root = norm(checkout).replace(/\/+$/, "") + "/";
  const p = norm(path);
  // A path that climbs back out is shown whole.
  return checkout && p.toLowerCase().startsWith(root.toLowerCase()) && !p.split("/").includes("..") ? p.slice(root.length) : p;
}

const tooLarge = "This is too large to show here. Allow it in the terminal, or deny it.";

export function card(r: PendingRequest, checkout = ""): Card {
  const input = (r.toolInput ?? {}) as Record<string, unknown>;
  const tool = visible(r.toolName);
  if (r.kind === "plan") {
    const plan = str(input["plan"]);
    if (r.truncated || plan === undefined) {
      return { title: "Plan ready", parts: [], canAllow: false, note: r.truncated ? tooLarge : "This plan cannot be shown here. Read it in the terminal, or reject it." };
    }
    return { title: "Plan ready", parts: [{ text: visible(plan) }], canAllow: true, prose: true };
  }
  if (r.kind === "question") {
    const title = "Claude asks";
    const questions = Array.isArray(input["questions"]) ? (input["questions"] as Record<string, unknown>[]) : [];
    const q = questions[0];
    const options = Array.isArray(q?.["options"]) ? (q["options"] as Record<string, unknown>[]) : [];
    const text = str(q?.["question"]);
    const own = !r.truncated && questions.length === 1 && q?.["multiSelect"] !== true && !!text;
    const choicesOf = (x: Record<string, unknown>): Choice[] =>
      (Array.isArray(x["options"]) ? (x["options"] as Record<string, unknown>[]) : []).map((o) => ({ value: str(o["label"]) ?? "", label: visible(str(o["label"]) ?? ""), description: visible(str(o["description"]) ?? "") }));
    const whole = (x: Record<string, unknown>) => !!str(x["question"]) && choicesOf(x).length > 0 && choicesOf(x).every((c) => c.value);
    // Several questions, or several answers, are one form.
    if (!r.truncated && (questions.length > 1 || q?.["multiSelect"] === true) && questions.every(whole)) {
      return {
        title,
        parts: [],
        canAllow: true,
        questions: questions.map((x) => ({ key: str(x["question"])!, text: visible(str(x["question"])!), multi: x["multiSelect"] === true, choices: choicesOf(x) })),
      };
    }
    if (r.truncated || questions.length !== 1 || q?.["multiSelect"] === true || !text || options.length === 0 || options.some((o) => !str(o["label"]))) {
      return {
        title,
        parts: questions.map((x) => ({ text: visible(str(x["question"]) ?? "") })),
        canAllow: false,
        note: r.truncated ? tooLarge : undefined,
        own,
      };
    }
    return {
      title,
      parts: [],
      canAllow: true,
      own,
      question: {
        text: visible(text),
        choices: options.map((o) => ({ value: str(o["label"])!, label: visible(str(o["label"])!), description: visible(str(o["description"]) ?? "") })),
      },
    };
  }

  const used = new Set<string>();
  const take = (key: string) => {
    const v = str(input[key]);
    if (v !== undefined) used.add(key);
    return v;
  };
  const parts: Part[] = [];
  const path = take("file_path") ?? take("notebook_path");
  const command = take("command");
  const title = path !== undefined ? `${tool} ${visible(relative(path, checkout))}` : tool;
  if (command !== undefined) parts.push({ text: visible(command) });
  if (r.toolName === "Edit") {
    const before = take("old_string");
    const after = take("new_string");
    const lines = [...(before ? signed("−", before) : []), ...(after ? signed("+", after) : [])];
    if (lines.length > 0) parts.push({ lines });
  } else if (r.toolName === "Write") {
    const content = take("content");
    if (content !== undefined) parts.push({ lines: signed("+", content) });
  }
  // Everything else the call carries is shown too.
  for (const [key, value] of Object.entries(input)) {
    if (used.has(key)) continue;
    parts.push({ label: visible(key), text: visible(typeof value === "string" ? value : JSON.stringify(value, null, 2)) });
  }
  if (r.truncated) return { title, parts, canAllow: false, note: tooLarge };
  return { title, parts, canAllow: true };
}

interface Settled {
  heading: string;
  lines: string[];
  tone: "waiting" | "closed";
}

/** What this window did about a request. */
export interface Answered {
  decision: "allow" | "deny" | "choice" | "approvePlan" | "dismiss";
  /** When it was sent, as shown. */
  at: string;
}

const verbs = { allow: "Allow", deny: "Deny", choice: "Answer", approvePlan: "Approve", dismiss: "Dismiss" };

/**
 * A request that is no longer open. "Confirmed" says only what is known: Claude
 * ran the tool. A desk approval of a long command can still be open when a
 * phone answers, and then it was the desk's approval that ran it.
 */
export function settled(r: PendingRequest, title: string, mine: Answered | undefined, confirmedAt?: string): Settled | undefined {
  const what = r.kind === "permission" ? title : r.kind === "plan" ? "the plan" : "the question";
  const sentHeading = mine ? `Sent ${mine.at}` : "Sent from a device";
  switch (r.outcome) {
    case "open":
      return undefined;
    case "sent":
      return { heading: sentHeading, lines: [mine ? `${verbs[mine.decision]}: ${what}` : what, "Waiting for Claude to confirm."], tone: "waiting" };
    case "confirmed":
      return {
        heading: confirmedAt ? `Confirmed ${confirmedAt}` : "Confirmed",
        lines: [r.kind === "permission" ? `${title} ran.` : r.kind === "plan" ? "Claude went on with the plan." : "Claude got an answer to the question."],
        tone: "closed",
      };
    case "deniedSent":
      return {
        heading: sentHeading,
        lines: [
          `${mine?.decision === "dismiss" ? "Dismiss" : "Deny"}: ${what}`,
          r.kind === "permission" ? "If it arrives in time, Claude does not run it and carries on." : "If it arrives in time, Claude carries on without it.",
        ],
        tone: "waiting",
      };
    case "answeredAtDesk":
      return { heading: "Closed", lines: [`No longer waiting for an answer from here: ${what}. It was answered or dropped on the desktop.`], tone: "closed" };
    case "timedOut":
      return {
        heading: "Timed out",
        lines: [
          `No answer was sent within 10 minutes: ${what}.`,
          "Claude is still asking in the terminal. Answer there.",
        ],
        tone: "closed",
      };
    case "expired":
      return { heading: "Closed", lines: [`The session ended or restarted before an answer: ${what}.`], tone: "closed" };
    case "unknown":
      return { heading: "Unknown", lines: [what, "Look in the terminal to see what happened."], tone: "closed" };
    case "unused":
      return { heading: "Closed", lines: [`Your answer was not used: ${what}.`], tone: "closed" };
  }
}

/** The requests of one session, oldest first, that a screen shows: the open ones and those it has seen. */
export const shown = (requests: readonly PendingRequest[], sessionId: string, seen: ReadonlySet<string>): PendingRequest[] =>
  requests.filter((r) => r.sessionId === sessionId && (r.outcome === "open" || seen.has(r.id)));

/** Changes when a card comes, goes or changes height, which moves the buttons below. */
export const layoutKey = (list: readonly PendingRequest[]): string => list.map((r) => `${r.id}:${r.outcome}`).join(" ");

/** The counter of each open card, by id, when more than one is open. Answered cards are not counted. */
export function cardPositions(list: readonly PendingRequest[]): Map<string, string> {
  const open = list.filter((r) => r.outcome === "open");
  if (open.length < 2) return new Map();
  return new Map(open.map((r, i) => [r.id, `${i + 1} of ${open.length}${i === 0 ? " waiting" : ""}`]));
}

export interface DialogChoice {
  key: string;
  label: string;
}

/**
 * The numbered choices of the dialog Claude draws, read from the terminal's
 * lines. Anything not recognised gives none, and the key row remains.
 */
export function dialogChoices(lines: readonly string[]): DialogChoice[] {
  const text = lines.map((l) => l.replace(/^[\s│|]+|[\s│|]+$/g, ""));
  let asked = -1;
  text.forEach((l, i) => {
    if (/^(Do you want|Would you like)\b.*\?$/.test(l)) asked = i;
  });
  if (asked < 0) return [];
  const out: DialogChoice[] = [];
  for (const l of text.slice(asked + 1)) {
    const m = /^(?:[❯>]\s*)?([1-9])\.\s+(.+)$/.exec(l);
    if (m && Number(m[1]) === out.length + 1) out.push({ key: m[1]!, label: `${m[1]}. ${m[2]}` });
    else if (out.length > 0 && l === "") break;
  }
  return out.length >= 2 ? out : [];
}
