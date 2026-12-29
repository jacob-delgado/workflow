import { AgentSessions } from './AgentSessions.tsx'
import { Approvals } from './Approvals.tsx'

// AgentsArea is Settings' agents: the sessions handed over to programs, and
// below them the writes those programs asked you to approve.
export function AgentsArea() {
  return (
    <div className="flex flex-col gap-section">
      <AgentSessions />
      <Approvals />
    </div>
  )
}
