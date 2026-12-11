// The notices this window has shown, newest first, for the Notifications
// dialog. Kept in memory for the window's life, and no more than a screenful.

export interface Notice {
  text: string;
  at: Date;
  sessionId?: string;
}

export const recentNotices = 30;

/** The list with a notice just shown, unless it repeats the newest one. */
export function addNotice(list: readonly Notice[], n: Notice, max = recentNotices): Notice[] {
  const newest = list[0];
  if (newest && newest.text === n.text && newest.sessionId === n.sessionId) return list as Notice[];
  return [n, ...list].slice(0, max);
}
