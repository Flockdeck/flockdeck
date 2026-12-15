// What git's words mean when a push, pull or fetch fails, and what to do
// next. Git says it in its own terms; this names the cause in plain words.

/** Why a push, pull or fetch failed and the next step, when git's words show it; undefined otherwise. */
export function remoteFailure(text: string): string | undefined {
  if (/\[rejected\]|fetch first|non-fast-forward/.test(text)) return "The remote has commits you do not have. Pull them, then push.";
  if (/Authentication failed|could not read Username|terminal prompts disabled|Permission denied \(publickey\)|invalid username or password|HTTP Basic: Access denied/i.test(text))
    return "Git could not sign in to the remote. Sign in with git in a terminal on the machine running Flockdeck, through your credential helper or SSH key, then try again.";
  if (/Repository not found|does not appear to be a git repository/i.test(text)) return "The remote was not found, or this account cannot see it. Check the remote's address in Git settings.";
  if (/Could not resolve host|Connection timed out|Connection refused|unable to access/i.test(text)) return "The remote could not be reached. Check that machine's network connection, then try again.";
  return undefined;
}

/** Whether a failed push was refused because the remote is ahead, so pulling first would let it through. */
export const behindRemote = (text: string): boolean => /\[rejected\]|fetch first|non-fast-forward/.test(text);
