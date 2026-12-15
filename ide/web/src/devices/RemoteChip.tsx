// The desk's chip for the machine a remote window is on, apart from Remote.tsx
// so that the phone does not load the chips.
import { useContext } from "preact/hooks";
import { useApp, useAppPick } from "../app/ctx.ts";
import { Chip } from "../controls/Buttons.tsx";
import { RemoteContext } from "./Remote.tsx";

export function RemoteChip() {
  const remote = useContext(RemoteContext);
  const app = useApp();
  const { conn } = useAppPick("conn");
  if (!remote) return null;
  const role = conn.status === "connected" ? conn.hello.role : undefined;
  return (
    <span>
      <Chip remote title={`Leave ${app.machine} and choose another machine`} onClick={() => remote.leave()}>
        Remote: {app.machine}
        {role && `, encrypted, ${role}`}
      </Chip>
    </span>
  );
}
