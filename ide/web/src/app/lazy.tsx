// Views that load their code the first time they show, so the start of the
// app does not wait for them. On a fast link the view simply appears; on a
// slow one Loading says so after a moment.
import type { ComponentType } from "preact";
import { useEffect, useState } from "preact/hooks";
import { Button, ErrorText } from "../controls/index.ts";
import { Loading } from "./bits.tsx";

/** A component whose code is loaded by load when it first renders. waiting is what shows meanwhile. */
export function lazy<P extends object>(load: () => Promise<ComponentType<P>>, waiting = "Loading..."): ComponentType<P> {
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
    useEffect(() => {
      if (loaded || failed) return;
      let live = true;
      start().then(
        () => live && setShown((n) => n + 1),
        () => live && setFailed(true),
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
    return (
      <div class="placeholder">
        <ErrorText as="p">This view did not load. Check the connection and try again.</ErrorText>
        <Button onClick={() => setFailed(false)}>Try again</Button>
      </div>
    );
  };
}
