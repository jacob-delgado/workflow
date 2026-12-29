import { useQuery, useQueryClient } from '@tanstack/react-query'
import { approveWrite, listApprovals, rejectWrite } from '@/api/generated'
import { listApprovalsQueryKey } from '@/api/generated/@tanstack/react-query.gen.ts'
import type { Approvals, PendingApproval } from '@/api/generated/types.gen.ts'

// readApprovals reads the writes an agent parked here that wait for you.
async function readApprovals(signal?: AbortSignal): Promise<Approvals> {
  const { data } = await listApprovals({ signal, throwOnError: true })

  return data
}

// useApprovals reads the writes waiting each time Settings opens on them, and
// again whenever the stream counts another number waiting: one parks, or
// expires, with nothing else to say so.
export function useApprovals(waiting: number) {
  return useQuery({
    queryKey: [...listApprovalsQueryKey(), waiting],
    queryFn: ({ signal }) => readApprovals(signal),
    staleTime: 0,
  })
}

// useApprove approves the write shown, by the digest of what was shown, so
// one that changed since is refused rather than run, then reads the list
// again. A refusal throws the API error, whose message is safe to show.
export function useApprove(): (shown: PendingApproval) => Promise<PendingApproval> {
  const client = useQueryClient()

  return async (shown) => {
    try {
      const { data } = await approveWrite({
        path: { id: shown.id },
        body: { digest: shown.digest },
        throwOnError: true,
      })

      return data
    } finally {
      await client.invalidateQueries({ queryKey: listApprovalsQueryKey() })
    }
  }
}

// useReject rejects the write shown, then reads the list again.
export function useReject(): (shown: PendingApproval) => Promise<PendingApproval> {
  const client = useQueryClient()

  return async (shown) => {
    try {
      const { data } = await rejectWrite({ path: { id: shown.id }, throwOnError: true })

      return data
    } finally {
      await client.invalidateQueries({ queryKey: listApprovalsQueryKey() })
    }
  }
}
