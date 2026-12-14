// Images attached to a session about to start, for the desk's New session and
// the phone's Start alike: each is uploaded as it is picked, and the session
// starts only once they are all there.
import { useState } from "preact/hooks";
import { useApp } from "../app/ctx.ts";
import { upload } from "./actions.ts";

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
          setProblem((e as Error).message);
        }
        setUploading((n) => n - 1);
      }
    },
  };
}
