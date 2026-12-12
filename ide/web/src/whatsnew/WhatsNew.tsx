// What's new: the notes the notice after an update opens (Notice.tsx).
import { Loading } from "../app/bits.tsx";
import { useEffect } from "preact/hooks";
import { useApp, useAppPick } from "../app/ctx.ts";
import { Placeholder } from "../controls/index.ts";
import { parse, type Block, type Inline } from "./markdown.ts";
import "./whatsnew.css";

/** The notes of the release the host runs, as a tab on the desk and a screen on the phone. */
export function WhatsNewView() {
  const app = useApp();
  const { whatsNew } = useAppPick("whatsNew");
  useEffect(() => {
    if (!whatsNew) void app.loadWhatsNew();
  }, []);
  if (!whatsNew) return <Loading text="Loading..." />;
  if (!whatsNew.notes) return <Placeholder>This version of Flockdeck has no release notes</Placeholder>;
  // The notes' own title is the page's heading.
  const blocks = parse(whatsNew.notes).filter((b) => !(b.kind === "heading" && b.level === 1));
  return (
    <article class="whatsnew page">
      <h1>What's new in Flockdeck {whatsNew.version}</h1>
      <Notes blocks={blocks} />
    </article>
  );
}

export function Notes({ blocks }: { blocks: Block[] }) {
  return (
    <>
      {blocks.map((b, i) =>
        b.kind === "heading" ? (
          <h2 key={i}>
            <Spans text={b.text} />
          </h2>
        ) : b.kind === "paragraph" ? (
          <p key={i}>
            <Spans text={b.text} />
          </p>
        ) : (
          <ul key={i}>
            {b.items.map((item, j) => (
              <li key={j}>
                <Spans text={item} />
              </li>
            ))}
          </ul>
        ),
      )}
    </>
  );
}

function Spans({ text }: { text: Inline[] }) {
  return (
    <>
      {text.map((s, i) =>
        s.kind === "code" ? (
          <code key={i}>{s.text}</code>
        ) : s.kind === "strong" ? (
          <b key={i}>{s.text}</b>
        ) : s.kind === "link" ? (
          <a key={i} href={s.href} target="_blank" rel="noreferrer">
            {s.text}
          </a>
        ) : (
          s.text
        ),
      )}
    </>
  );
}
