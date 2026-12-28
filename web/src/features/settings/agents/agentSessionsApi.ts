import { useQuery, useQueryClient } from '@tanstack/react-query'
import { handOverAgentSession, listAgentSessions, revokeAgentSession } from '@/api/generated'
import { listAgentSessionsQueryKey } from '@/api/generated/@tanstack/react-query.gen.ts'
import type {
  AgentSessionGrant,
  AgentSessions,
  HandedOverAgentSession,
} from '@/api/generated/types.gen.ts'

// readAgentSessions reads the live agent sessions this run handed over.
async function readAgentSessions(signal?: AbortSignal): Promise<AgentSessions> {
  const { data } = await listAgentSessions({ signal, throwOnError: true })

  return data
}

// useAgentSessions reads the live agent sessions each time Settings opens on
// them: one expires on its own, and nothing pushes that it did.
export function useAgentSessions() {
  return useQuery({
    queryKey: listAgentSessionsQueryKey(),
    queryFn: ({ signal }) => readAgentSessions(signal),
    staleTime: 0,
  })
}

// useHandOver hands an agent session over as grant asks and answers it and
// the file it was written to, never its token, then reads the list again. A
// refusal throws the API error, whose message is safe to show.
export function useHandOver(): (grant: AgentSessionGrant) => Promise<HandedOverAgentSession> {
  const client = useQueryClient()

  return async (grant) => {
    try {
      const { data } = await handOverAgentSession({ body: grant, throwOnError: true })

      return data
    } finally {
      await client.invalidateQueries({ queryKey: listAgentSessionsQueryKey() })
    }
  }
}

// useRevoke revokes the agent session id names, then reads the list again.
export function useRevoke(): (id: string) => Promise<void> {
  const client = useQueryClient()

  return async (id) => {
    try {
      await revokeAgentSession({ path: { id }, throwOnError: true })
    } finally {
      await client.invalidateQueries({ queryKey: listAgentSessionsQueryKey() })
    }
  }
}
