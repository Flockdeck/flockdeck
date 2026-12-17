// Views that load their code the first time they show, so the start of the
// app does not wait for them. On a fast link the view simply appears; on a
// slow one Loading says so after a moment. A page from before an update
// cannot load them at all, and says to reload.
import type { ComponentType } from "preact";
import { useEffect, useState } from "preact/hooks";
// Each from its own module: this is in the entry, which the controls as a whole are not.
import { PlainButton } from "../controls/PlainButton.tsx";
import { ErrorText } from "../controls/Notes.tsx";
import { Loading } from "./loading.tsx";
import { pageUpdated } from "./updated.ts";

/**
 * A component whose code is loaded by load when it first renders. waiting is
 * what shows meanwhile. updated says, after a failed load, whether Flockdeck
 * was updated since the page opened.
 */
export function lazy<P extends object>(load: () => Promise<ComponentType<P>>, waiting = "Loading...", updated: () => Promise<boolean> = pageUpdated): ComponentType<P> {
  let loaded: ComponentType<P> | undefined;
  let loading: Promise<ComponentType<P>> | undefined;
  const start = () =>
    (loading ??= load().then(
      (c) => (loaded = c),
      (e: unknown) => {
        // The next render tries again.
        loading = undefined;
        throw e;
      },
    ));
  return function Lazy(p: P) {
    const [, setShown] = useState(0);
    const [failed, setFailed] = useState(false);
    const [stale, setStale] = useState(false);
    useEffect(() => {
      if (loaded || failed) return;
      let live = true;
      start().then(
        () => live && setShown((n) => n + 1),
        async () => {
          const old = await updated().catch(() => false);
          if (!live) return;
          setStale(old);
          setFailed(true);
        },
      );
      return () => {
        live = false;
      };
    }, [failed]);
    if (loaded) {
      const View = loaded;
      return <View {...p} />;
    }
    if (!failed) return <Loading text={waiting} />;
    if (stale)
      return (
        <div class="placeholder">
          <ErrorText as="p">Flockdeck was updated since this page opened. Reload the page to open this view.</ErrorText>
          <PlainButton onClick={() => location.reload()}>Reload</PlainButton>
        </div>
      );
    return (
      <div class="placeholder">
        <ErrorText as="p">This view did not load. Check the connection and try again.</ErrorText>
        <PlainButton onClick={() => setFailed(false)}>Try again</PlainButton>
      </div>
    );
  };
}
