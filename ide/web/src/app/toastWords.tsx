// The words of a notice, read out from a region that is on the page before the
// notice is: a screen reader may not read a region that arrives with its words.
import { useAppPick } from "./ctx.ts";
import { visible } from "./text.ts";

/** The live region for the notice's words. */
export function ToastWords() {
  const { toast } = useAppPick("toast");
  return (
    <p class="sr" aria-live="polite">
      {toast ? visible(`${toast.title}. ${toast.text}`) : ""}
    </p>
  );
}
