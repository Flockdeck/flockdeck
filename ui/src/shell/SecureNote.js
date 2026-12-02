// What a window reached through the relay says when its encrypted control
// connection could not be made. The code is the one this window computed from
// its own key and the machine's (securecontrol.js), never one it was sent.
import { html } from "../html.js";

/** secureWords is the sentence for a status that is a problem, or "". */
export function secureWords(status) {
  const state = status && status.state;
  if (state === "unverified") return "The encrypted connection was refused. This window needs its key verified on the machine Flockdeck runs on, and full access.";
  if (state === "mismatch") return "This machine's key is not the one this window saved, so the encrypted connection was not opened. If you did not reset Remote there, do not trust this connection. If you did, clear this site's data and open the page again.";
  if (state === "failed") return "The encrypted connection could not be made: " + String(status.reason || "no reason given") + ".";
  return "";
}

export function SecureNote({ status, inline = false }) {
  const words = secureWords(status);
  if (!words) return null;
  return html`<div class=${"secure-note" + (inline ? " secure-note--inline" : "")} role=${inline ? "status" : "alert"}>
    <p>${words} Until it works, this window cannot start agents, send prompts or change git.</p>
    ${status.code
      ? html`<p>On that machine run <code>flockdeck remote verify DEVICE -desk</code>, with this device's name from <code>flockdeck remote devices</code>, and check that it shows this code:</p>
          <p class="remote-fingerprint">${status.code}</p>`
      : null}
  </div>`;
}
