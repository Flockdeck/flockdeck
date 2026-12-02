// The view model of the team graph: pure functions from a graph message to what
// the views draw. There is no DOM, no socket and no clock here. The message is
// described by docs/team-graph.md and api/schema/team-graph.schema.json.
//
// Rules this file keeps:
//
// - Order is the graph's. Teams, nodes, children, edges and needs-you items come
//   out in the order the message has them. team.NeedsYou is the one place that
//   orders the needs, so nothing here sorts them.
// - A field or a value this file does not know is ignored, never an error. The
//   schema says new values may appear (a node kind, an edge kind, a need kind, a
//   waitingOn kind, a delivery state).
// - Every text is untrusted. It is copied as a string and never read as markup or
//   code. A value of the wrong type becomes an empty string or a zero.
// - A message that is not a graph gives an empty model, not a throw.
// - Nothing is recursive and no list of the message is spread into a call, so a
//   chain of 20000 panes or 300000 needs is built, not thrown on.
// - A team whose manager is not a node has tree null. A member the tree does not
//   reach (that case, or a member not linked to its manager) is in the team's
//   unlinked list, so it does not vanish.
//
// Gap in the backend: the graph carries the team of a pane (team, parent,
// children) but not the tab a helper was started in with `spawn -tab`, so there
// is no tab grouping to draw. The model does not guess one.

import { askedRecords, isCovered } from "./overlapAsked.js";

// The words a scrubbed prompt is given when a graph is sent through the relay (internal/server/relayscrub.go).
const DETAILS_ON_DESKTOP = "details on the desktop";

// The kinds of needs-you item the graph can carry, in the order the schema lists them.
const NEED_KINDS = ["permission", "ask", "conflict", "down", "setup", "stale-unread", "stuck"];

const NEED_LABELS = {
  permission: "Wants to run something",
  ask: "Asks a question",
  conflict: "Changes the same file as another pane",
  down: "Ended",
  setup: "Needs setting up",
  "stale-unread": "Has unread mail and is idle",
  stuck: "Is working but has written nothing for a while",
};

/** The kinds drawn without the amber: mail left unread by a pane that is idle, and a pane gone quiet. They are in the box's block and do not make the box loud. */
export const QUIET_KINDS = ["stale-unread", "stuck"];

/** isLoud says a list of needs holds one that asks something of the person now. A pane that ended has its block in red and its box is not drawn loud. */
export function isLoud(needs) {
  return !!needs && needs.some((n) => !QUIET_KINDS.includes(n.kind) && n.kind !== "down" && !n.asked);
}

/** A short reason for a kind of need. A kind this file does not know is shown as it is. */
export function needLabel(kind) {
  return Object.prototype.hasOwnProperty.call(NEED_LABELS, kind) ? NEED_LABELS[kind] : str(kind);
}

/**
 * How far a message has got, lowest first. A state not in the list ranks -1.
 * A pane with a terminal moves queued, notified, woken, read. A structured pane is
 * sent mail as prompts and moves queued, delivered, handled; a message whose turn
 * was cancelled or refused goes back to queued, and one given up on is undeliverable.
 */
export const DELIVERY_ORDER = ["queued", "notified", "woken", "delivered", "read", "handled", "undeliverable"];

/** The states in which the receiver has the message: read it, been sent it as a prompt, or finished the turn that carried it. */
const DELIVERED_STATES = ["delivered", "read", "handled"];

/** isDelivered says the receiver has the message. A state this file does not know is not delivered. */
export function isDelivered(state) {
  return DELIVERED_STATES.includes(state);
}

export function deliveryRank(state) {
  return DELIVERY_ORDER.indexOf(state);
}

function str(v) {
  return typeof v === "string" ? v : "";
}

function num(v) {
  return typeof v === "number" && Number.isFinite(v) ? v : 0;
}

function list(v) {
  return Array.isArray(v) ? v : [];
}

function ids(v) {
  return list(v).filter((x) => typeof x === "string" && x !== "");
}

function isObject(v) {
  return v !== null && typeof v === "object" && !Array.isArray(v);
}

function needOf(raw, team) {
  const n = isObject(raw) ? raw : {};
  const kind = str(n.kind);
  const text = str(n.text);
  const item = {
    id: str(n.id),
    kind,
    known: NEED_KINDS.includes(kind),
    label: needLabel(kind),
    pane: str(n.pane),
    time: str(n.time),
    text,
    // The text was replaced before it left the desk; there is nothing to show but the fact.
    textHidden: text === DETAILS_ON_DESKTOP,
    team,
  };
  if (str(n.other)) item.other = str(n.other);
  return item;
}

function waitingOf(raw) {
  const w = isObject(raw) ? raw : {};
  return { kind: str(w.kind) || "none", text: str(w.text), ref: str(w.ref) };
}

function nodeOf(raw) {
  const n = isObject(raw) ? raw : {};
  return {
    pane: str(n.pane),
    kind: str(n.kind) || "terminal",
    // A structured pane is driven over a protocol. Its detail stays on the desk.
    structured: n.kind === "structured",
    parent: str(n.parent),
    children: ids(n.children),
    team: str(n.team),
    orphaned: n.orphaned === true,
    waitingOn: waitingOf(n.waitingOn),
    name: str(n.name),
    label: str(n.label),
    labelAuto: n.labelAuto === true,
    peer: str(n.peer),
    role: str(n.role),
    agent: str(n.agent),
    shell: n.shell === true,
    status: str(n.status) || "unknown",
    activity: str(n.activity),
    since: str(n.since),
    live: str(n.live),
    branch: str(n.branch),
    dirty: num(n.dirty),
    untracked: num(n.untracked),
    ahead: num(n.ahead),
    behind: num(n.behind),
    unread: num(n.unread),
    autoReview: n.autoReview === true,
    autoApproved: num(n.autoApproved),
    spendUSD: num(n.spendUSD),
    // Messages this pane sent that are still only queued (the push counts them all).
    undelivered: num(n.undelivered),
    lastOutput: str(n.lastOutput),
  };
}

function edgeOf(raw) {
  const e = isObject(raw) ? raw : {};
  return {
    kind: str(e.kind),
    from: str(e.from),
    to: str(e.to),
    id: num(e.id),
    time: str(e.time),
    text: str(e.text),
    // true or false from a server that says (API 1.6), null from one that does not.
    cut: typeof e.cut === "boolean" ? e.cut : null,
    delivery: str(e.delivery),
    deliveryRank: deliveryRank(str(e.delivery)),
  };
}

function teamOf(raw, byPane) {
  const t = isObject(raw) ? raw : {};
  const id = str(t.id);
  const team = {
    id,
    manager: str(t.manager),
    members: ids(t.members),
    goal: str(t.goal),
    started: str(t.started),
    // The panes under each capped pane are counted from the tree below: the push does not carry the count. It can be
    // below the desk's, which still counts a helper whose parent in between has closed.
    caps: list(t.caps)
      .filter(isObject)
      .map((c) => ({ pane: str(c.pane), used: 0, max: num(c.max) })),
    needs: list(t.needs).map((n) => needOf(n, id)),
    needsHidden: num(t.needsHidden),
    tree: null,
  };
  const built = treeOf(team.manager || team.id, byPane, team.members);
  team.tree = built.tree;
  for (const c of team.caps) c.used = below(team.tree, c.pane);
  // A member the tree does not reach: the manager is not a node, or a member is
  // not linked to it. It is listed here so that it does not vanish.
  team.unlinked = [];
  for (const m of team.members) {
    const n = byPane.get(m);
    if (n && !built.seen.has(m)) team.unlinked.push(n);
  }
  return team;
}

// below counts the panes under pane in a tree built by treeOf, 0 when it is not in the tree.
function below(tree, pane) {
  if (!tree) return 0;
  const stack = [tree];
  while (stack.length > 0) {
    const n = stack.pop();
    if (n.pane === pane) {
      let count = 0;
      const sub = n.children.slice();
      while (sub.length > 0) {
        const c = sub.pop();
        count++;
        for (const k of c.children) sub.push(k);
      }
      return count;
    }
    for (const c of n.children) stack.push(c);
  }
  return 0;
}

// The tree of a team, built from each node's children, with a pane that names
// the node as its parent added when the node does not list it. A pane appears
// once: a loop or a second parent in a message that is not as the schema says
// cannot repeat a node or run forever. It is built with a loop and a stack, not
// by recursion, so a chain of any length is built. tree is null when the root is
// not a node; seen is every pane the tree holds.
function treeOf(rootId, byPane, members) {
  const seen = new Set();
  const childrenOf = new Map();
  for (const id of members) {
    const n = byPane.get(id);
    if (n && n.parent && byPane.has(n.parent)) {
      if (!childrenOf.has(n.parent)) childrenOf.set(n.parent, []);
      childrenOf.get(n.parent).push(id);
    }
  }
  const frameOf = (id, depth) => {
    const n = byPane.get(id);
    const order = n.children.slice();
    const extra = childrenOf.get(id);
    if (extra) {
      const listed = new Set(order);
      for (const e of extra) if (!listed.has(e)) order.push(e);
    }
    return { node: { pane: id, depth, children: [] }, order, next: 0 };
  };
  if (!byPane.has(rootId)) return { tree: null, seen };
  seen.add(rootId);
  const root = frameOf(rootId, 0);
  const stack = [root];
  while (stack.length > 0) {
    const top = stack[stack.length - 1];
    if (top.next >= top.order.length) {
      stack.pop();
      continue;
    }
    const c = top.order[top.next++];
    if (!byPane.has(c) || seen.has(c)) continue;
    seen.add(c);
    const f = frameOf(c, top.node.depth + 1);
    top.node.children.push(f.node);
    stack.push(f);
  }
  return { tree: root.node, seen };
}

/** A model of nothing, for a message that is not a graph. */
export function emptyModel() {
  return {
    ok: false,
    root: "",
    project: "",
    teams: [],
    nodes: [],
    byPane: new Map(),
    solo: [],
    soloNeeds: [],
    soloNeedsHidden: 0,
    needs: [],
    needsByPane: new Map(),
    edges: { spawn: [], message: [], sent: [] },
    undelivered: [],
    panesHidden: 0,
    sendMessageUnread: 0,
  };
}

/**
 * buildGraphModel turns a graph message into what the views draw.
 *
 * - teams: each team with its needs, a tree (pane, depth, children) and the
 *   members the tree does not reach (unlinked).
 * - nodes and byPane: every node, in the message's order, by pane id.
 * - solo: the panes in no team, as nodes. soloNeeds: their needs.
 * - needs: every need, the teams' lists in the teams' order and then the solo
 *   list, each list as the graph gave it.
 * - needsByPane: pane id to its needs, a conflict under both of its panes.
 * - edges: spawn, message and sent edges apart, each in the graph's order.
 * - undelivered: message edges the receiver does not have yet: queued, notified,
 *   woken and undeliverable ones, and a state this file does not know. Read,
 *   delivered and handled ones are delivered. It is not the amber rule: only
 *   "queued" is "not told yet" (see
 *   Edges.js).
 */
export function buildGraphModel(msg, asked = askedRecords()) {
  if (!isObject(msg) || msg.type !== "graph") return emptyModel();
  const nodes = list(msg.nodes).map(nodeOf).filter((n) => n.pane !== "");
  const byPane = new Map();
  for (const n of nodes) if (!byPane.has(n.pane)) byPane.set(n.pane, n);

  const teams = list(msg.teams).map((t) => teamOf(t, byPane));
  const soloNeeds = list(msg.soloNeeds).map((n) => needOf(n, ""));
  // A file overlap the manager was asked about, with no new files since, waits on the workers: it is marked asked and is not counted as needing the person.
  const markAsk = (n) => {
    if (n.kind === "conflict" && isCovered(asked && asked[n.id], n.text)) n.asked = true;
  };
  for (const t of teams) for (const n of t.needs) markAsk(n);
  for (const n of soloNeeds) markAsk(n);
  const needs = [];
  // Loops, not needs.push(...list): a spread of a very long list throws.
  for (const t of teams) for (const n of t.needs) if (!n.asked) needs.push(n);
  for (const n of soloNeeds) if (!n.asked) needs.push(n);

  const needsByPane = new Map();
  const note = (id, item) => {
    if (!id) return;
    if (!needsByPane.has(id)) needsByPane.set(id, []);
    needsByPane.get(id).push(item);
  };
  // The panes still carry an asked overlap (its chip and its quiet block), though it is not in needs.
  const shownNeeds = [];
  for (const t of teams) for (const n of t.needs) shownNeeds.push(n);
  for (const n of soloNeeds) shownNeeds.push(n);
  for (const item of shownNeeds) {
    note(item.pane, item);
    if (item.other && item.other !== item.pane) note(item.other, item);
  }

  for (const t of teams) t.needs = t.needs.filter((n) => !n.asked);
  const soloCounted = soloNeeds.filter((n) => !n.asked);

  const edges = { spawn: [], message: [], sent: [] };
  for (const raw of list(msg.edges)) {
    const e = edgeOf(raw);
    if (Object.prototype.hasOwnProperty.call(edges, e.kind)) edges[e.kind].push(e);
  }

  return {
    ok: true,
    root: str(msg.root),
    project: str(msg.project),
    teams,
    nodes,
    byPane,
    solo: ids(msg.solo)
      .map((id) => byPane.get(id))
      .filter(Boolean),
    soloNeeds: soloCounted,
    soloNeedsHidden: num(msg.soloNeedsHidden),
    needs,
    needsByPane,
    edges,
    undelivered: edges.message.filter((e) => !isDelivered(e.delivery)),
    panesHidden: num(msg.panesHidden),
    sendMessageUnread: num(msg.sendMessageUnread),
  };
}

/** The panes that ask something of the person, in the order of the needs-you list. */
export function panesNeedingYou(model) {
  const out = [];
  const seen = new Set();
  for (const item of model.needs) {
    for (const id of [item.pane, item.other]) {
      if (id && !seen.has(id)) {
        seen.add(id);
        out.push(id);
      }
    }
  }
  return out;
}

/** spanOf is a number of whole minutes as the outline writes a time: "now", "12m", "5h" or "3d" (hours up to 47). */
export function spanOf(m) {
  if (m < 1) return "now";
  if (m < 60) return m + "m";
  const h = Math.floor(m / 60);
  return h < 48 ? h + "h" : Math.floor(h / 24) + "d";
}

/** STUCK_MS is how long a working terminal pane may write nothing before it is called stuck. It is the desk's own rule (team.StuckAfter, internal/team/graph.go); keep the two equal. */
export const STUCK_MS = 10 * 60 * 1000;

function timeOf(iso) {
  const t = Date.parse(iso);
  return Number.isFinite(t) && t >= Date.UTC(2000, 0, 1) ? t : NaN;
}

/**
 * stuckOf says a pane is working and has written nothing to its terminal for
 * STUCK_MS: { minutes } (how long it has been quiet), or null. A structured pane
 * has no output stream and is never stuck. A pane with no last-output time is
 * not stuck.
 */
export function stuckOf(node, now) {
  if (!node || node.structured || stateKey(node) !== "working") return null;
  const t = timeOf(node.lastOutput);
  if (Number.isNaN(t)) return null;
  const quiet = now - t;
  return quiet >= STUCK_MS ? { minutes: Math.floor(quiet / 60000) } : null;
}

// What a pane is doing, as the outline ranks it: its activity, else its status.
function stateKey(node) {
  return node.activity && node.activity !== "unknown" ? node.activity : node.status;
}

/** needsYou says a pane waits on the person or ended: a need that is not quiet, or a waiting, blocked or ended state. */
export function needsYouOf(model, pane) {
  const n = model.byPane.get(pane);
  if (!n) return false;
  const state = stateKey(n);
  return (model.needsByPane.get(pane) || []).some((x) => !QUIET_KINDS.includes(x.kind) && !x.asked) || state === "waiting" || state === "blocked" || state === "exited" || state === "failed";
}

// The frames of every team's tree by pane, built once per model. The outline's rows
// (Tree.js rowsOf) walk the same frames, so a roll-up counts exactly the rows it hides.
const FRAMES = new WeakMap();
function framesOf(model) {
  let m = FRAMES.get(model);
  if (m) return m;
  m = new Map();
  for (const t of model.teams) {
    if (!t.tree) continue;
    const stack = [t.tree];
    while (stack.length > 0) {
      const f = stack.pop();
      if (m.has(f.pane)) continue;
      m.set(f.pane, f);
      for (const c of f.children) stack.push(c);
    }
  }
  FRAMES.set(model, m);
  return m;
}

/**
 * rollupOf counts the panes below one: { below, needYou }, over the team's tree
 * (the same panes the outline lists under it). It walks with a stack, so a chain
 * of any length is counted.
 */
export function rollupOf(model, pane) {
  const node = model.byPane.get(pane);
  if (!node) return { below: 0, needYou: 0 };
  const frame = framesOf(model).get(pane);
  let below = 0;
  let needYou = 0;
  if (frame) {
    const seen = new Set([pane]);
    const stack = frame.children.slice();
    while (stack.length > 0) {
      const f = stack.pop();
      if (seen.has(f.pane) || !model.byPane.has(f.pane)) continue;
      seen.add(f.pane);
      below++;
      if (needsYouOf(model, f.pane)) needYou++;
      for (const c of f.children) stack.push(c);
    }
  }
  return { below, needYou };
}

const labelsOf = new WeakMap();

/** shownName is what a pane is called wherever one name is drawn: its label, else its name, else its id. */
export function shownName(node) {
  return (node && (node.label || node.name || node.pane)) || "";
}

/**
 * labelOf is the name a row shows for a pane. It is the pane's label, else its name, unless
 * another pane has the same one (helpers started from one project often do): then
 * it is the role and a short stable name, "worker · tabs per goal": the task
 * title if the pane has one, else the pane's name. Never the live line or a message. A label that is still shared gets the start of the
 * pane id so no two rows read the same.
 */
export function labelOf(model, pane) {
  const n = model && model.byPane && model.byPane.get(pane);
  if (!n) return pane;
  let labels = labelsOf.get(model);
  if (!labels) {
    labels = new Map();
    const count = new Map();
    const nameOf = shownName;
    for (const x of model.nodes) count.set(nameOf(x), (count.get(nameOf(x)) || 0) + 1);
    const made = new Map();
    for (const x of model.nodes) {
      if (count.get(nameOf(x)) < 2) {
        labels.set(x.pane, nameOf(x));
        continue;
      }
      // Stable text only: never the live line or a message, which change under the row and repeat the Doing column.
      const what = x.label || x.name || "";
      const label = [x.role, what].filter(Boolean).join(" · ") || nameOf(x);
      made.set(label, (made.get(label) || 0) + 1);
      labels.set(x.pane, label);
    }
    for (const x of model.nodes) {
      const l = labels.get(x.pane);
      if (made.get(l) > 1) labels.set(x.pane, l + " · " + x.pane.slice(0, 4));
    }
    labelsOf.set(model, labels);
  }
  return labels.get(pane) || pane;
}
