// An earlier conversation read on the phone, over Start's Earlier list. Its
// code loads the first time one is read.
import { Button } from "../../controls/index.ts";
import { ConversationView } from "../../sessions/Conversation.tsx";

export function Reader(p: { projectId: string; conversationId: string; find?: string; onStarted: (sessionId: string) => void; onBack: () => void }) {
  return (
    <>
      <ConversationView projectId={p.projectId} conversationId={p.conversationId} find={p.find} open={p.onStarted} phone />
      {/* At the bottom, where the thumb is; the header's Back is at the top. */}
      <div class="phone-page">
        <Button onClick={p.onBack}>Back to Earlier</Button>
      </div>
    </>
  );
}
