# How it works

From a folder of repositories to merged branches, with your phone in hand for
the questions in between. Each step names what you press in Flockdeck.

## Open a folder of repositories

On the first screen, press **Choose folder...** and pick the folder you work
in. It can be one repository or a folder that holds several, and Flockdeck
names each repository as it is on disk. Projects lists every folder you have
opened, so you can switch between them.

## Start sessions in their own worktrees

Press **New session**, type a first message if you like, and press **Start
session**. **New worktree** is chosen first, so each session gets a git
worktree of its own, in a folder beside the project, on a branch of its own.
Sessions working at the same time never edit the same files.

## Follow them in Sessions and Needs you

**Sessions** lists every session with its state: working, waiting or
finished. **Next waiting**, at the top, shows how many sessions wait for you
and opens the next of them. With many sessions, group them by project or by
state, and filter them by state or by name. **Needs you** lists only the
sessions waiting for an answer, each with its project and what it is waiting
for.

## Answer a prompt from the desktop or your phone

When Claude asks for permission, answer it in **Needs you** with **Allow** or
**Deny**, and a reason if you want Claude to try another way. On your phone,
the same question comes as a card with the same buttons. **Queue prompt**
takes your next instruction while Claude works, and Flockdeck types it in
once Claude waits at its prompt.

## Review the branch

Choose **Review its branch** in a session's menu, or **Review** on its
worktree's row. It shows the commits the project's branch lacks and each
changed file side by side. Comment on a line to send it to the session, or
press **Ask for changes...** on the merge card to tell it what to change.

## Merge, then tidy up

The merge card says whether the branch merges cleanly and lists any conflict
before you start. **Merge...** shows the exact commit before anything is
merged, and **Fast-forward** sits beside it when the project's branch has not
moved. Once it is merged, the card offers **End session...** for the sessions
still in that worktree and **Remove worktree...** to remove it with its
branch.

## Pair your phone by QR code or email

In Settings, under **Devices**, press **Pair a device** and scan the QR code
with your phone, or open its one-time link. Check that the 40-digit safety
code on the phone matches the one on your computer, and the phone is paired.
A phone can also ask for a link by email under **Other ways to pair**; it
joins as Watch until you compare its code at the computer and choose
**Compare codes, then make Owner...**.
