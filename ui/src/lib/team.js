// The Team panel's data: a project's messages and agents, as the desktop
// sends them, and the commands that change them. The roster is the graph, so it
// is not drawn here beyond naming who a message can go to. The desktop still
// sends the task board in the same push; nothing here reads it.
//
// Everything is read defensively and every string in it came from an agent or a
// person, so the views draw it as text. The panel is for the machine Flockdeck
// runs on: the desktop refuses every one of these commands to a window reached
// through the relay, and the store does not send them from one.

export const TEAM_RELAY_WORDS = "The Team panel is used on the machine Flockdeck runs on, not from a window reached through the relay.";

const str = (v) => (typeof v === "string" ? v : "");
const num = (v) => (Number.isInteger(v) && v > 0 ? v : 0);
const list = (v) => (Array.isArray(v) ? v : []);
const obj = (v) => (v && typeof v === "object" ? v : {});

function actorOf(a) {
  const x = obj(a);
  return { name: str(x.name), role: str(x.role), pane: str(x.pane), user: x.user === true };
}

/** actorWords says who did something: "you", or "api (worker)". */
export function actorWords(a) {
  if (a.user) return "you";
  return a.role && a.role !== a.name ? (a.name || a.pane || "an agent") + " (" + a.role + ")" : a.name || a.pane || "an agent";
}

/** messageOf reads one message. to is the pane it was delivered to. */
export function messageOf(m) {
  const x = obj(m);
  const from = actorOf(x.from);
  return {
    id: num(x.id), from, system: x.system === true, to: str(x.to), toName: str(x.toName), toRole: str(x.toRole), time: str(x.time),
    text: str(x.text), cut: x.cut === true, read: x.read === true, seen: x.seen === true,
    delivery: str(x.delivery), route: str(x.route), stopReason: str(x.stopReason), attempts: num(x.attempts),
  };
}

/** teamOf reads the desktop's picture of a project, or null before it has sent one. */
export function teamOf(msg) {
  if (!msg || typeof msg !== "object") return null;
  const c = obj(msg.counts);
  return {
    root: str(msg.root), project: str(msg.project), hasManager: msg.hasManager === true,
    roster: list(msg.roster).filter((r) => r && typeof r.pane === "string").map((r) => ({
      pane: r.pane, name: str(r.name), role: str(r.role), status: str(r.status), unread: num(r.unread), open: num(r.open),
      activity: str(r.activity), finished: r.finished === true, locked: r.locked === true,
    })),
    counts: { open: num(c.open), messages: num(c.messages), unread: num(c.unread), unseen: num(c.unseen) },
    messages: list(msg.messages).map(messageOf).filter((m) => m.id),
    messagesHidden: num(msg.messagesHidden),
  };
}

/** resultOf reads the answer to a command that changes something. */
export function resultOf(msg) {
  const x = obj(msg);
  return {
    req: str(x.req), op: str(x.op), ok: x.ok === true, error: str(x.error), warning: str(x.warning),
    told: num(x.told), sent: num(x.sent), closed: num(x.closed), skipped: list(x.skipped).filter((v) => typeof v === "string"),
  };
}

/** resultWords is what an answer says in a sentence, or "" when it needs nothing said. */
export function resultWords(r) {
  if (!r.ok) return r.error || "That could not be done.";
  const said = [];
  if (r.op === "msgSend") said.push(r.sent === 1 ? "Sent to 1 pane." : "Sent to " + r.sent + " panes.");
  if (r.op === "teamClose") {
    said.push(r.closed ? "Closed " + r.closed + (r.closed === 1 ? " pane." : " panes.") : "No pane was closed.");
    if (r.skipped.length) said.push("Left open: " + r.skipped.join("; ") + ".");
  }
  if (r.told && r.op !== "msgSend") said.push(r.told === 1 ? "1 pane was told." : r.told + " panes were told.");
  if (r.warning) said.push(r.warning);
  return said.join(" ");
}

// --- commands. A command carries the project it is for and a request id the
// answer repeats. One that would be refused for what it holds is null. Each is
// written out with its name, which is also how the parity scan finds it.
export const fullMessageCommand = (root, id, req) => (id ? { cmd: "msgList", root, req, msgId: id } : null);
export function sendMessageCommand(root, target, text, req) {
  const to = str(target).trim();
  const t = str(text).trim();
  return to && t ? { cmd: "msgSend", root, req, target: to, text: t } : null;
}

/** seenCommand marks a message seen; id is the pane whose inbox it is in. */
export const seenCommand = (root, m, req) => (m.id && m.to ? { cmd: "msgSeen", root, req, id: m.to, msgId: m.id } : null);

/** finishedOf are the panes Close finished would close now, as the desktop last
 *  judged them: idle or exited cleanly, and not locked. It judges each again as it
 *  closes it. */
export const finishedOf = (roster) => roster.filter((r) => r.finished && !r.locked);
export const teamCloseCommand = (root, panes, req) => (panes.length ? { cmd: "teamClose", root, req, panes } : null);
