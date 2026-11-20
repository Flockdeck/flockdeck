// The Team dialog: a project's messages and agents. The roster is the graph,
// so it appears here only as the names a message can be sent to.
//
// The person acts as themselves: a message is theirs. The desktop pushes the
// whole picture whenever the messages change, so the dialog only sends and
// draws what comes back. Every string in it came from an agent or a person and
// is drawn as text.
//
// The dialog is for the machine Flockdeck runs on; Live does not draw it in a
// window reached through the relay.
import { useEffect, useRef, useState } from "../vendor/hooks.mjs";
import { html } from "../html.js";
import { LIST } from "./keys.js";
import { Dialog } from "./Dialog.js";
import { Confirm } from "./Confirm.js";
import { ago } from "../lib/remote.js";
import {
  actorWords, fullMessageCommand, messageOf, finishedOf, resultOf, resultWords, seenCommand, sendMessageCommand, teamCloseCommand, teamOf,
} from "../lib/team.js";

/** ONE_AT_A_TIME are the sends that change something: asked again before the answer they would send or close twice. */
const ONE_AT_A_TIME = ["send", "close"];

/** PENDING_MS is how long a send waits for its answer before the button is ready again; an answer lost with a dropped connection does not lock it for good. */
export const PENDING_MS = 20000;

/** deliveryWords is what the message list says of how far a message got: "read" for a terminal pane, the delivery state for a pane sent prompts. */
export function deliveryWords(m) {
  if (m.route === "prompt") return m.delivery ? ", " + m.delivery + (m.stopReason && m.delivery !== "delivered" ? " (" + m.stopReason.replace(/_/g, " ") + ")" : "") : "";
  return m.read ? ", read" : "";
}

/** Team is the dialog. team is the store's team push, messages its latest msgList
 *  answer and result its latest answer to a command that changed something. gone is the reason the project can no longer be
 *  read, root the project asked for, send the store's send. */
export function Team({ team: teamMsg, messages: messagesMsg, result: resultMsg, gone, root, connection = "", send, onClose, clock = () => Date.now() }) {
  const team = teamOf(teamMsg);
  const [tab, setTab] = useState("messages");
  const [text, setText] = useState("");
  const [target, setTarget] = useState("");
  // The panes a close is being asked about, or null.
  const [closing, setClosing] = useState(null);
  const [problem, setProblem] = useState("");
  const [said, setSaid] = useState("");
  const [full, setFull] = useState({});
  const reqs = useRef(0);
  // The ids of the messages whose whole text was asked for. A push is judged only by those it carries.
  const wholeOut = useRef(new Set());
  const pending = useRef(new Map());
  // The timers that free a send whose answer does not come, by req: one is cleared when its answer comes, all when the dialog closes.
  const timers = useRef(new Map());
  // The kinds of send that have no answer yet, for the buttons.
  const [waiting, setWaiting] = useState(() => new Set());
  const syncWaiting = () => setWaiting(new Set(pending.current.values()));
  const forgetPending = () => {
    for (const t of timers.current.values()) clearTimeout(t);
    timers.current.clear();
    pending.current.clear();
    syncWaiting();
  };
  useEffect(() => () => { for (const t of timers.current.values()) clearTimeout(t); timers.current.clear(); }, []);
  // A connection that changed took the answers that were being waited for with it: the buttons are ready again, not after the wait.
  const linked = useRef(connection);
  useEffect(() => {
    const was = linked.current;
    linked.current = connection;
    if (connection !== was && connection && was) forgetPending();
  }, [connection]);
  const floor = useRef(resultMsg ? resultMsg.seq : 0);
  const msgFloor = useRef(messagesMsg ? messagesMsg.seq : 0);
  const at = team ? team.root : root;

  const go = (c, kind) => {
    if (!c) return false;
    if (ONE_AT_A_TIME.includes(kind) && [...pending.current.values()].includes(kind)) return false;
    const ok = send(c) !== false;
    setProblem(ok ? "" : "The request could not be sent. Check the connection.");
    if (ok) {
      pending.current.set(c.req, kind);
      syncWaiting();
      timers.current.set(c.req, setTimeout(() => {
        timers.current.delete(c.req);
        if (pending.current.delete(c.req)) syncWaiting();
      }, PENDING_MS));
      setSaid("");
      if (kind === "whole") wholeOut.current.add(c.msgId);
    }
    return ok;
  };
  const next = () => "u" + ++reqs.current;

  // The first push is asked for by the page that opened the dialog.
  // An answer to something sent from here: say it, and empty the form it came from.
  useEffect(() => {
    if (!resultMsg || resultMsg.seq <= floor.current) return;
    floor.current = resultMsg.seq;
    const r = resultOf(resultMsg);
    const kind = pending.current.get(r.req);
    if (kind === undefined) return;
    pending.current.delete(r.req);
    clearTimeout(timers.current.get(r.req));
    timers.current.delete(r.req);
    syncWaiting();
    setSaid(r.ok ? resultWords(r) : "");
    setProblem(r.ok ? "" : resultWords(r));
    if (!r.ok) return;
    if (kind === "send") setText("");
  }, [resultMsg && resultMsg.seq]);
  const tabKey = (e) => {
    const ids = ["messages", "agents"];
    const i = ids.indexOf(tab);
    const j = e.key === LIST.right ? (i + 1) % 2 : e.key === LIST.left ? (i + 1) % 2 : e.key === LIST.home ? 0 : e.key === LIST.end ? 1 : -1;
    if (j < 0) return;
    e.preventDefault();
    setTab(ids[j]);
    setSaid("");
    const b = e.currentTarget.parentNode && e.currentTarget.parentNode.querySelector("#team-tab-" + ids[j]);
    if (b) b.focus();
  };
  // The whole text of a message that was cut.
  useEffect(() => {
    if (!messagesMsg || messagesMsg.seq <= msgFloor.current) return;
    msgFloor.current = messagesMsg.seq;
    const ms = (Array.isArray(messagesMsg.messages) ? messagesMsg.messages : []).map(messageOf);
    const asked = wholeOut.current;
    let failed = false;
    for (const m of ms) {
      if (!m.id || !asked.has(m.id)) continue;
      asked.delete(m.id);
      if (m.cut) failed = true;
      else setFull((f) => ({ ...f, [m.id]: m.text }));
    }
    // An empty answer is the desk saying the message is not there.
    if (failed || (ms.length === 0 && asked.size)) {
      if (!failed) asked.clear();
      setProblem("The whole message could not be shown. It may be too long or no longer there.");
    }
  }, [messagesMsg && messagesMsg.seq]);

  const targets = team ? [...new Set(team.roster.flatMap((r) => [r.name, r.role, r.pane]).filter(Boolean))] : [];

  const messagesTab = () => html`
    <div class="team-form">
      <input type="text" class="dialog-field" id="team-to" list="team-targets" aria-label="To a role, a name or a pane" placeholder="To a role, a name or a pane" value=${target}
        autocomplete="off" onInput=${(e) => setTarget(e.target.value)} />
      <textarea class="dialog-field" id="team-text" aria-label="Message" placeholder="Message" rows="3" value=${text} onInput=${(e) => setText(e.target.value)}></textarea>
      <button type="button" class="dialog-btn dialog-btn--primary" id="team-send" disabled=${!target.trim() || !text.trim() || waiting.has("send")}
        onClick=${() => go(sendMessageCommand(at, target, text, next()), "send")}>Send message</button>
    </div>
    ${team.messages.length === 0 ? html`<p class="dialog-note" id="team-no-messages">No messages yet.</p>` : null}
    <ul class="team-messages" id="team-messages">
      ${team.messages.map((m) => html`<li key=${m.id + ":" + m.to} class=${"team-message" + (m.seen || m.from.user ? "" : " is-unseen")} data-ctx="message" data-message=${m.id}>
        <div class="team-who">${m.system ? "Flockdeck" : actorWords(m.from)} to ${m.toName || m.to}${m.toRole ? " (" + m.toRole + ")" : ""}, ${ago(m.time, clock())}${deliveryWords(m)}</div>
        <p class="team-body">${full[m.id] !== undefined ? full[m.id] : m.text}${m.cut && full[m.id] === undefined ? "…" : ""}</p>
        <div class="team-row">
          ${m.cut && full[m.id] === undefined
            ? html`<button type="button" class="dialog-btn team-whole" onClick=${() => go(fullMessageCommand(at, m.id, next()), "whole")}>Show all</button>`
            : null}
          ${!m.seen && !m.from.user
            ? html`<button type="button" class="dialog-btn team-seen" onClick=${() => go(seenCommand(at, m, next()), "seen")}>Mark seen</button>`
            : null}
        </div>
      </li>`)}
    </ul>
    ${team.messagesHidden ? html`<p class="dialog-note">${team.messagesHidden} older messages are not listed.</p>` : null}`;

  // Closing is the desk's to judge: it checks each pane again as it closes it, and
  // the answer names any it left open.
  const closePanes = (panes) => go(teamCloseCommand(at, panes.map((r) => r.pane), next()), "close");
  const finished = team ? finishedOf(team.roster) : [];
  const agentsTab = () => html`
    <div class="team-row">
      <button type="button" class="dialog-btn" id="team-close-finished" disabled=${finished.length === 0} onClick=${() => setClosing(finished)}
        title="Close the idle or exited panes of this project. Panes that are working or waiting, have background work or are locked are left.">
        Close finished${finished.length ? " (" + finished.length + ")" : ""}…</button>
    </div>
    ${team.roster.length === 0 ? html`<p class="dialog-note" id="team-no-agents">No agent is open in this project.</p>` : null}
    <ul class="team-list" id="team-agents" aria-label=${team.roster.length === 1 ? "1 agent" : team.roster.length + " agents"}>
      ${team.roster.map((r) => html`<li key=${r.pane} class="team-task" data-ctx="rosterRow" data-pane=${r.pane}>
        <span class="team-title">${r.name || r.pane}</span>
        <span class="team-meta">${[r.role, r.activity || r.status, r.unread ? r.unread + " unread" : "", r.locked ? "locked" : ""].filter(Boolean).join(" · ")}</span>
        <button type="button" class="dialog-btn team-close" id=${"team-close-" + r.pane} disabled=${!r.finished || r.locked}
          title=${r.locked ? "This pane is locked against closing." : r.finished ? "Close this pane. It is idle or has exited." : "Only an idle or exited pane can be closed here."}
          onClick=${() => setClosing([r])}>Close</button>
      </li>`)}
    </ul>
    ${closing
      ? html`<${Confirm} title=${"Close " + closing.length + (closing.length === 1 ? " finished pane?" : " finished panes?")}
          words=${[closing.map((r) => r.name || r.pane).join(", ") + ". Each is checked again as it closes, and one that has started working is left open."]}
          label=${"Close " + closing.length + (closing.length === 1 ? " pane" : " panes")}
          onConfirm=${() => { const ps = closing; setClosing(null); closePanes(ps); }} onCancel=${() => setClosing(null)} />`
      : null}`;

  const unseen = team ? team.counts.unseen : 0;
  return html`
    <${Dialog} id="team" title=${"Team" + (team && team.project ? ", " + team.project : "")} onClose=${onClose} focus="#team-tab-messages" wide>
      <div class="team-tabs" role="tablist" aria-label="Team">
        <button type="button" role="tab" class=${"team-tab" + (tab === "messages" ? " is-active" : "")} id="team-tab-messages" aria-selected=${tab === "messages" ? "true" : "false"} aria-controls="team-panel" tabindex=${tab === "messages" ? "0" : "-1"} onKeyDown=${tabKey} onClick=${() => { setTab("messages"); setSaid(""); }}>
          Messages${unseen ? " (" + unseen + " new)" : ""}</button>
        <button type="button" role="tab" class=${"team-tab" + (tab === "agents" ? " is-active" : "")} id="team-tab-agents" aria-selected=${tab === "agents" ? "true" : "false"} aria-controls="team-panel" tabindex=${tab === "agents" ? "0" : "-1"} onKeyDown=${tabKey} onClick=${() => { setTab("agents"); setSaid(""); }}>
          Agents${team && team.roster.length ? " (" + team.roster.length + ")" : ""}</button>
      </div>
      ${problem ? html`<p class="dialog-note dialog-note--error" id="team-problem" role="alert">${problem}</p>` : null}
      ${said ? html`<p class="dialog-note" id="team-said" role="status">${said}</p>` : null}
      ${gone ? html`<p class="dialog-note dialog-note--error" id="team-gone" role="alert">${gone}</p>` : null}
      ${!team && !gone ? html`<p class="dialog-note" id="team-loading" role="status">Reading the team…</p>` : null}
      <div id="team-panel" role="tabpanel" aria-labelledby=${"team-tab-" + tab}>
        ${team && tab === "messages" ? messagesTab() : null}
        ${team && tab === "agents" ? agentsTab() : null}
      </div>
      <datalist id="team-targets">${targets.map((t) => html`<option key=${t} value=${t}></option>`)}</datalist>
      <div class="dialog-foot">
        <button type="button" class="dialog-btn" onClick=${onClose}>Close</button>
      </div>
    <//>
  `;
}
