// What git's words mean when a git action fails, and what to do next. Git
// says it in its own terms; this names the cause in plain words, above git's.

/** Whether a failed push was refused because the remote is ahead, so pulling first would let it through. */
export const behindRemote = (text: string): boolean => /\[rejected\]|fetch first|non-fast-forward/.test(text);

/** Why a git action failed and the next step, when git's words show it; undefined otherwise. */
export function gitFailure(text: string): string | undefined {
  // The remote's own refusal goes first: its "[remote rejected]" is not the "[rejected]" of a remote that is ahead.
  if (/\[remote rejected\]/.test(text)) return "The remote refused the push by its own rules, such as a protected branch. What it said is below.";
  if (behindRemote(text)) return "The remote has commits you do not have. Pull them, then push.";
  if (/Authentication failed|could not read Username|terminal prompts disabled|Permission denied \(publickey\)|invalid username or password|HTTP Basic: Access denied/i.test(text))
    return "Git could not sign in to the remote. Sign in with git in a terminal on the machine running Flockdeck, through your credential helper or SSH key, then try again.";
  if (/Repository not found|does not appear to be a git repository/i.test(text)) return "The remote was not found, or this account cannot see it. Check the remote's address in Git settings.";
  if (/Could not resolve host|Connection timed out|Connection refused|unable to access/i.test(text)) return "The remote could not be reached. Check that machine's network connection, then try again.";
  if (/Author identity unknown|Please tell me who you are|empty ident name|no email was given/i.test(text))
    return "Git does not know whose name to put on the commit. Set it with git config --global user.name and user.email in a terminal on the machine, then commit again.";
  if (/failed to sign the data|cannot run gpg/i.test(text)) return "Git could not sign the commit. Check the signing key git is set to use on the machine, then commit again.";
  if (/Unable to create '[^']*\.lock'/i.test(text)) return "Another git program is working in this repository. Wait for it to finish, then try again.";
  if (/You are not currently on a branch/i.test(text)) return "This checkout is on a commit, not a branch. Make a branch here from Branches, then try again.";
  if (/would be overwritten by merge/i.test(text)) return "Your uncommitted changes touch files the pull would change. Commit or shelve them, then pull again.";
  return undefined;
}

/** A git action's failure: what it means in plain words when that is known, and git's own words below. */
export function GitFailure({ text }: { text: string }) {
  const said = gitFailure(text);
  return (
    <div role="alert">
      {said && <p class="is-bad">{said}</p>}
      <pre class="output is-bad">{text}</pre>
    </div>
  );
}
