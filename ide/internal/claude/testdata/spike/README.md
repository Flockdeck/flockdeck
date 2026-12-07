# Replays of the Windows spike

Claude Code 2.1.336 on Windows 11, hooks logged while a script answered some
requests and keys in the terminal answered others. Paths are shortened.

Each line is a step: `hook` is a payload as Claude sent it, `answer` is the
decision printed for the nth PermissionRequest, `gone` is the nth hook being
killed (No or Esc at the desk) and `expire` is its time running out.
