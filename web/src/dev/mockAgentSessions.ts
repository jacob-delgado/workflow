import type {
  AgentSession,
  AgentSessionGrant,
  AgentSessions,
  HandedOverAgentSession,
} from '@/api/generated/types.gen.ts'
import { zAgentSessionGrant } from '@/api/generated/zod.gen.ts'
import { hour } from '@/lib/dates.ts'

// The mockup's agent sessions: one handed over to a coding agent this morning,
// and those handed over or revoked since the page loaded.

// AgentRoute is a route of the agent sessions, as the mockup's server asks it.
type AgentRoute = (asked: { params: Record<string, string>; body: unknown }) => unknown

// handedOver are the live sessions, so a hand-over or a revoke shows on the
// read after it, as it would against a server, until the page loads again,
// and how many have been handed over since it loaded, which numbers each
// new one's id, so no two share one, a revoke between them or not.
const handedOver: { sessions: AgentSession[]; made: number } = {
  made: 0,
  sessions: [
    {
      id: 'K7QF2M9XWA',
      name: 'claude in web',
      tier: 'notify',
      expires: new Date(Date.now() + 6 * hour).toISOString(),
    },
  ],
}

// mockHandOver hands a session over as grant asks, answering it and the file
// a server would have written it to.
function mockHandOver(grant: AgentSessionGrant): HandedOverAgentSession {
  handedOver.made += 1
  const id = `MOCK${String(handedOver.made).padStart(6, '0')}`
  const session: AgentSession = {
    id,
    name: grant.name,
    tier: grant.tier,
    expires: new Date(Date.now() + (grant.hours ?? 8) * hour).toISOString(),
  }
  handedOver.sessions = [...handedOver.sessions, session]

  return { session, file: `/run/user/1000/workflow/agent-${id}.json` }
}

// agentSessionRoutes are the agent sessions' list, hand-over and revoke.
export function agentSessionRoutes(): Record<string, AgentRoute> {
  return {
    'GET /api/agent-sessions': (): AgentSessions => ({ sessions: [...handedOver.sessions] }),
    'POST /api/agent-sessions': ({ body }) =>
      Response.json(mockHandOver(zAgentSessionGrant.parse(body)), { status: 201 }),
    'DELETE /api/agent-sessions/{id}': ({ params }) => {
      handedOver.sessions = handedOver.sessions.filter((each) => each.id !== params.id)

      return new Response(null, { status: 204 })
    },
  }
}
