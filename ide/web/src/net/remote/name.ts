// The cleaning of names the other side chose, apart from the encodings
// (text.ts), which the entry does not need.

// What the host's CleanName removes: anything not graphic (control, format,
// private use, unassigned, surrogate, line and paragraph separators), the
// replacement character, and what is ignored when shown, variation selectors
// included.
const hidden = /[^\p{L}\p{M}\p{N}\p{P}\p{S}\p{Zs}]|[\p{Default_Ignorable_Code_Point}\ufffd]/gu;

/**
 * A machine or device name as ide/docs/channel.md section 5.4 cleans it: none of the characters
 * above, and at most 64 characters.
 */
export function cleanName(name: unknown, fallback = "unnamed machine"): string {
  if (typeof name !== "string") return fallback;
  const kept = [...name.replace(hidden, "").trim()].slice(0, 64).join("").trim();
  return kept || fallback;
}
