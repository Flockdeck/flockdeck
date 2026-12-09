// How the client writes a time of day and a date.
export const clock = (at: Date, seconds = false) => at.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: seconds ? "2-digit" : undefined });

export const day = (at: Date) => at.toLocaleDateString([], { day: "numeric", month: "short" });
