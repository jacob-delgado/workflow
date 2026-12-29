import type {
  AgentSession,
  AgentSessionGrant,
  AgentSessions,
  Approvals,
  HandedOverAgentSession,
  PendingApproval,
} from '@/api/generated/types.gen.ts'
import { zAgentSessionGrant } from '@/api/generated/zod.gen.ts'
import { hour } from '@/lib/dates.ts'

// The mockup's agent sessions: one handed over to a coding agent this morning,
// and those handed over or revoked since the page loaded; and the
// announcement that agent asked for, parked for approval.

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
      projects: ['PROJ'],
      forge_issues: false,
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
    projects: grant.projects ?? ['PROJ'],
    forge_issues: grant.forge_issues ?? false,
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

// parked are the writes the mockup's agent parked that still wait, until a
// decision takes one, or the page loads again.
const parked: { waiting: PendingApproval[] } = {
  waiting: [
    {
      id: 'PARKED0001',
      write: 'announce',
      surface: 'web',
      actor: 'agent session claude in web',
      parked_at: new Date(Date.now() - 5 * 60 * 1000).toISOString(),
      expires_at: new Date(Date.now() + 55 * 60 * 1000).toISOString(),
      destination: '#api-team',
      channel: '#api-team',
      text: 'Ana opened a pull request: https://github.com/acme/api/pull/42\nPROJ-42 Redact tokens in the request log',
      pull: 42,
      head: '4f1c2e9a7b3d5c6e8f0a1b2c3d4e5f6a7b8c9d0e',
      moment: 'ready',
      when_ci_passes: false,
      method: '',
      decision: 'waiting',
      digest: 'mockdigest0001',
    },
  ],
}

// decided is the write params.id names, decided as decision, taken from
// those waiting.
function decided(id: string | undefined, decision: 'approved' | 'rejected'): unknown {
  const write = parked.waiting.find((each) => each.id === id)
  if (write === undefined) {
    return Response.json(
      { code: 'not_found', detail: 'no write waits for approval by that id' },
      { status: 404 },
    )
  }
  parked.waiting = parked.waiting.filter((each) => each !== write)

  return { ...write, decision, decided_at: new Date().toISOString() }
}

// approvalRoutes are the writes waiting, and their approve and reject.
export function approvalRoutes(): Record<string, AgentRoute> {
  return {
    'GET /api/approvals': (): Approvals => ({ approvals: [...parked.waiting] }),
    'POST /api/approvals/{id}/approve': ({ params }) => decided(params.id, 'approved'),
    'POST /api/approvals/{id}/reject': ({ params }) => decided(params.id, 'rejected'),
  }
}
