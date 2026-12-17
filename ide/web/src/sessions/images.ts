// Images for a session, on the desk and the phone alike: those attached to a
// session about to start, each uploaded as it is picked, the session starting
// only once they are all there; and those sent to a running session.
import { useState } from "preact/hooks";
import type { Session } from "../../../proto/ts/proto.ts";
import { useApp } from "../app/ctx.ts";
import { attachToSession, upload } from "./actions.ts";
import { errorText } from "../app/errors.ts";

export interface Attached {
  name: string;
  path: string;
}

export function useImageUploads(projectId: string | undefined) {
  const app = useApp();
  const [images, setImages] = useState<Attached[]>([]);
  const [uploading, setUploading] = useState(0);
  const [problem, setProblem] = useState<string>();
  return {
    images,
    /** Whether an image is still on its way, which the session would start without. */
    uploading: uploading > 0,
    problem,
    remove: (i: Attached) => setImages((list) => list.filter((x) => x !== i)),
    async attach(files: File[]) {
      setProblem(undefined);
      setUploading((n) => n + files.length);
      for (const f of files) {
        try {
          const path = await upload(app, projectId!, f);
          setImages((list) => [...list, { name: f.name, path }]);
        } catch (e) {
          setProblem(errorText(e, app.machine));
        }
        setUploading((n) => n - 1);
      }
    },
  };
}

/**
 * Images sent to a running session, one after another so their paths go into
 * Claude's prompt in the order picked, and whether any is still on its way:
 * over the relay that takes a while.
 */
export function useSessionAttach() {
  const app = useApp();
  const [attaching, setAttaching] = useState(false);
  return {
    attaching,
    attach(session: Session, files: readonly File[]) {
      if (files.length === 0) return;
      setAttaching(true);
      void (async () => {
        for (const f of files) await attachToSession(app, session, f);
      })().finally(() => setAttaching(false));
    },
  };
}
