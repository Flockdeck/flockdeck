// A test run starting and ending, for a screen reader, from a region on the
// page before it starts. The desktop window draws it beside Announcer.
import { Announce } from "../controls/index.ts";
import { useApp } from "../app/ctx.ts";
import { useSelect } from "../app/store.ts";
import { announcedText } from "./tests.ts";

export function TestsSaid() {
  const app = useApp();
  return <Announce text={useSelect(app.desk.tests.store, (s) => announcedText(s.summary))} />;
}
