// The time, read again every so often while a view says how long ago something was.
import { useEffect, useState } from "preact/hooks";

/** Date.now(), read again every `every` milliseconds while on. */
export function useNow(on: boolean, every = 30_000): number {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!on) return;
    setNow(Date.now());
    const t = setInterval(() => setNow(Date.now()), every);
    return () => clearInterval(t);
  }, [on, every]);
  return now;
}
