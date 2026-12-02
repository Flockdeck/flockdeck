// The views the strip's switch chooses between, other than the Team outline
// (graph/Tree.js): Changes (what changed in one pane's working tree) and Replay.
import { useEffect, useState } from "../vendor/hooks.mjs";
import { html } from "../html.js";
import { Changes, NO_TREE_WORDS } from "../drawer/Changes.js";
import { TeamChanges } from "../changes/TeamChanges.js";
import { CHANGES_TEAM_CAP } from "../lib/changesteam.js";
import { capsOf, hasCap } from "../lib/apiversion.js";
import { isViewer } from "../lib/role.js";

/** VIEWS are the views of the switch, in the order it shows them. */
export const VIEWS = [["changes", "Changes"], ["replay", "Replay"]];

/** TREE_VIEW is the outline of the team (rows with the activity feed beside it). It
 *  leads the switch and is the page's first view once HAS_TREE is true. */
export const TREE_VIEW = ["tree", "Team"];

/** HAS_TREE says the outline is built into this page: the switch leads with it
 *  and the page starts on it. */
export const HAS_TREE = true;

/** viewsOf is the views of the switch in order, with the Tree first when the page has it. */
export function viewsOf(hasTree = HAS_TREE) {
  return hasTree ? [TREE_VIEW, ...VIEWS] : VIEWS;
}

/** firstViewOf is the view the page starts on. */
export function firstViewOf(hasTree = HAS_TREE) {
  return hasTree ? TREE_VIEW[0] : VIEWS[0][0];
}

/** REPLAY_WORDS is what the Replay view says: it has nothing to draw yet. */
export const REPLAY_WORDS = "Replay will show a lane for each agent over time, with its status, the messages between agents and the files that overlapped, and a slider to move back along it.";
export const REPLAY_NO_DATA_WORDS = "Flockdeck does not record that history yet, so there is nothing to replay. It will appear here when it does.";

/** reviewersOf are the agents that can be asked to review a branch: agent panes, not shells, the manager first. */
export function reviewersOf(nodes) {
  return nodes.filter((n) => n && n.pane && !n.shell).sort((a, b) => (b.role === "manager") - (a.role === "manager")).map((n) => ({ pane: n.pane, name: n.name || n.pane }));
}

/** ChangesView is the Changes tab of the drawer as a view of its own: for the open
 *  agent when it has a directory, else the manager, else the first agent that has
 *  one. The agent can be changed here. nodes are the graph's nodes, statePanes the
 *  state push's panes (they carry the directory). */
export function ChangesView(props) {
  // A desktop that offers the team-wide list gets it; an older one gets one agent's tree.
  const { nodes, snap, store } = props;
  if (!hasCap(snap.hello, CHANGES_TEAM_CAP)) return html`<${OneTreeChanges} ...${props} />`;
  const names = {};
  for (const n of nodes) names[n.pane] = n.name || n.pane;
  return html`<div class="view view--changes">
    <div class="view-head"><h2 class="view-title">Changes</h2></div>
    <${TeamChanges} data=${snap.changesTeam} names=${names} remote=${!!snap.remote} viewer=${isViewer(snap)} gone=${snap.changesTeamGone} store=${store}
      caps=${capsOf(snap.hello)} reviewers=${reviewersOf(nodes)}
      result=${snap.changesTeamResult} checks=${snap.changesChecks} connected=${snap.connection === "open"} session=${snap.session} git=${snap.branchGit}
      diffs=${snap.changesDiffs} results=${snap.changesTeamResults} />
  </div>`;
}

function OneTreeChanges({ nodes, statePanes, openPane, snap, store }) {
  const withTree = nodes.filter((n) => statePanes && statePanes[n.pane] && statePanes[n.pane].cwd);
  const [picked, setPicked] = useState("");
  const fallback = withTree.find((n) => n.pane === openPane) || withTree.find((n) => n.role === "manager") || withTree[0] || null;
  const node = withTree.find((n) => n.pane === picked) || fallback;
  useEffect(() => {
    if (picked && !withTree.some((n) => n.pane === picked)) setPicked("");
  }, [withTree.length]);
  if (!node) return html`<div class="view view--changes"><p class="view-note">${NO_TREE_WORDS}</p></div>`;
  const pane = statePanes[node.pane];
  return html`<div class="view view--changes">
    <div class="view-head">
      <h2 class="view-title">Changes</h2>
      <label class="view-pick">For
        <select class="view-select" aria-label="Agent whose changes are shown" value=${node.pane} onChange=${(e) => setPicked(e.target.value)}>
          ${withTree.map((n) => html`<option key=${n.pane} value=${n.pane} selected=${n.pane === node.pane}>${n.name || n.pane}</option>`)}
        </select>
      </label>
    </div>
    <${Changes} key=${node.pane} cwd=${pane.cwd} git=${[pane.dirty, pane.untracked, pane.ahead, pane.behind].join("/")} snap=${snap} store=${store} />
  </div>`;
}

/** Replay is the view that has nothing to draw yet, and says so. */
export function Replay() {
  return html`<div class="view view--replay">
    <div class="view-head"><h2 class="view-title">Replay</h2></div>
    <p class="view-note">${REPLAY_WORDS}</p>
    <p class="view-note">${REPLAY_NO_DATA_WORDS}</p>
  </div>`;
}
