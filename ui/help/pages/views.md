# The team views

The switch above the main area chooses how the project is drawn: **Team**,
**Changes** and **Replay**. Team is the one the
window opens on. A pane's own terminal and conversation are in the
drawer, which any row or card can open.

## Team

An outline with one row for each agent. A helper is indented under the agent that
started it, and within a level the rows that need you come first, then ended
panes, then working ones, then the rest. A row shows the agent, its role,
what it is doing now, how long it has been in that state, and, on a team's
manager, what the team has cost.

A row with an amber bar is waiting on you for a permission or a question. A red
bar is a pane that ended. Chips on a row say what else is going on: a file
overlap with another agent, what the agent is waiting on, messages not yet read,
and a quiet "stuck" for a working agent that has written nothing to its terminal
for a while. A chip that names another agent is a link: hovering or focusing it
lights both rows.

The outline is one tab stop. The arrow keys move between rows, <kbd>Home</kbd>
and <kbd>End</kbd> go to the ends, and <kbd>Enter</kbd> or <kbd>Space</kbd> opens
the agent in the drawer. <kbd>Esc</kbd> closes the drawer and puts the keyboard
back on the row.

## Goal tabs

Each team has a tab along the top, named after its goal, and a **Solo** tab holds
panes in no team. A tab shows how many of its agents need you, or a dot for
whether it is working. Choosing a tab limits the views to that team.

- **Rename** by double-clicking a tab, or from the **+** menu. An empty name
  puts the goal's own back. Names are at most 80 characters.
- **Reorder** by dragging a tab, or with **Move left** and **Move right** in the
  **+** menu.
- **Archive** with the × on the tab. This hides the tab in this window and
  nothing else: the team keeps working, and a tab that gains an agent needing you
  puts a dot on the **+** menu. **Archived goals** in that menu bring it back.

Names, order and archived goals are kept on the machine Flockdeck runs on and are
not sent to a window reached through the [relay](#remote), which has no goal tabs.
