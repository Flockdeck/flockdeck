// The way back to a terminal's newest output, on the desk and on the phone.
import { useEffect, useState } from "preact/hooks";
import { Button } from "../controls/index.ts";
import "./latest.css";

/** What Latest reads of a terminal: xterm's, or a test's stand-in. */
export interface Scrolls {
  buffer: { active: { viewportY: number; baseY: number } };
  onScroll(listener: () => void): { dispose(): void };
  scrollToBottom(): void;
}

/** Shown while the terminal is scrolled up from its newest output, and goes back to it. */
export function Latest(p: { term: Scrolls }) {
  const up = () => p.term.buffer.active.viewportY < p.term.buffer.active.baseY;
  const [away, setAway] = useState(up);
  useEffect(() => {
    setAway(up());
    const off = p.term.onScroll(() => setAway(up()));
    return () => off.dispose();
  }, [p.term]);
  if (!away) return null;
  return (
    <div class="term-latest">
      <Button small hint="Scroll to the newest output" onClick={() => p.term.scrollToBottom()}>
        Latest
      </Button>
    </div>
  );
}
