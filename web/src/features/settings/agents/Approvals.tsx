import { useId } from 'react'
import { apiErrorMessage } from '@/api/apiError.ts'
import type { PendingApproval } from '@/api/generated/types.gen.ts'
import { useHealthStore } from '@/api/health.ts'
import { withWarning } from '@/features/messaging/withWarning.ts'
import { useSnapshotStore } from '@/api/snapshot.ts'
import { Button } from '@/lib/Button.tsx'
import { OutcomeLine, type Teller, useOutcome } from '@/lib/Outcome.tsx'
import { Failure, Reading, Unread, useShownRefusal } from '@/lib/Status.tsx'
import { useAsyncAction } from '@/lib/useAsyncAction.ts'
import { writtenMoment } from '@/lib/dates.ts'
import { shortHash } from '@/lib/utils.ts'
import { useApprovals, useApprove, useReject } from './approvalsApi.ts'

// Approvals is Settings' Approvals area: each announcement, Summary post or
// merge an agent asked for past what it was granted, shown whole — the text
// as it would be posted and where, or the pull request, the head and the
// method — for you to approve, which runs exactly that, or reject. Approving
// text you have not read is a way for an agent to send it out, so the text
// is never cut short here.
export function Approvals() {
  const headingId = useId()

  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-group">
      <h2 id={headingId} className="text-base font-semibold">
        Approvals
      </h2>
      <p className="text-xs text-muted-foreground">
        An announcement, a Summary post or a merge an agent asks for waits here for you, for an
        hour. Read it whole: approving runs exactly what is shown, and nothing else.
      </p>
      <ApprovalsBody />
    </section>
  )
}

// ApprovalsBody is the writes waiting, or why they could not be read.
function ApprovalsBody() {
  const waiting = useSnapshotStore((state) => state.snapshot?.approvals_waiting ?? 0)
  const query = useApprovals(waiting)
  const refusal = useShownRefusal(query.error, query.isPending)
  const outcome = useOutcome()

  if (refusal !== null) {
    return (
      <Unread
        reason={apiErrorMessage(refusal, 'The writes waiting for approval could not be read.')}
        refusals={query.errorUpdateCount}
        retrying={query.isFetching}
        onRetry={() => {
          void query.refetch()
        }}
      />
    )
  }

  if (query.data === undefined) {
    return <Reading>Reading the writes waiting for approval…</Reading>
  }

  return (
    <>
      {query.data.approvals.length === 0 ? (
        <p className="text-sm text-muted-foreground">Nothing waits for your approval.</p>
      ) : (
        query.data.approvals.map((asked) => <Asked key={asked.id} asked={asked} tell={outcome} />)
      )}
      <OutcomeLine said={outcome.said} />
    </>
  )
}

// whatOf is what asked would do, in words: the post and where it goes, or
// the merge and by what.
function whatOf(asked: PendingApproval): string {
  switch (asked.write) {
    case 'announce':
      return `post the announcement of #${String(asked.pull)} to ${asked.destination}`
    case 'postActivity':
      return `post the Summary to ${asked.destination}`
    case 'mergePullRequest':
      return `merge #${String(asked.pull)} by ${asked.method}`
  }
}

// gateOf is what else decides whether asked runs as shown, in words: the
// head a merge merges only at, or the pull request an announcement is of,
// its moment, the head its CI gate reads, and whether it waits for that CI
// to pass; nothing for a Summary.
function gateOf(asked: PendingApproval): string {
  const head = shortHash(asked.head)
  switch (asked.write) {
    case 'announce':
      return asked.when_ci_passes
        ? `; announces #${String(asked.pull)} as ${momentWords(asked.moment)}, and posts only once CI has passed at ${head}`
        : `; announces #${String(asked.pull)} as ${momentWords(asked.moment)}, its CI read at ${head}`
    case 'postActivity':
      return ''
    case 'mergePullRequest':
      return `; merges only at ${head}`
  }
}

// momentWords is an announcement's moment, in words.
function momentWords(moment: string): string {
  return moment === 'merged' ? 'merged' : 'ready for review'
}

// doneWords are what an approval of asked says once it ran, before the
// server's warning of an announcement whose claim it could not confirm.
function doneWords(asked: PendingApproval): string {
  switch (asked.write) {
    case 'announce':
      return `Approved: the announcement went to ${asked.destination}.`
    case 'postActivity':
      return `Approved: the Summary went to ${asked.destination}.`
    case 'mergePullRequest':
      return `Approved: #${String(asked.pull)} merged.`
  }
}

// whereAsked is where asked was asked for, in words.
function whereAsked(asked: PendingApproval): string {
  return asked.surface === 'web' ? 'asked on the web' : 'asked over workflow mcp'
}

// Asked is one write waiting: who asked for what, what else decides whether
// it runs, the whole text a post would send, and its approve and reject.
function Asked({ asked, tell }: { asked: PendingApproval; tell: Teller }) {
  const headingId = useId()
  const merges = asked.write === 'mergePullRequest'

  return (
    <article
      aria-labelledby={headingId}
      className="flex flex-col gap-item border-t border-border pt-2"
    >
      <h3 id={headingId} className="text-sm font-medium break-words">
        {asked.actor} asks to {whatOf(asked)}
      </h3>
      <p className="text-xs text-muted-foreground">
        {whereAsked(asked)}; waits until {writtenMoment(new Date(asked.expires_at))}
        {gateOf(asked)}
      </p>
      {merges ? null : (
        <pre
          aria-label="Text to post"
          className="max-h-80 overflow-auto rounded border border-border p-2 text-xs whitespace-pre-wrap break-words"
        >
          {asked.text}
        </pre>
      )}
      <Decide asked={asked} tell={tell} />
    </article>
  )
}

// Decide is the approve and the reject of asked, held back under --dry-run,
// where nothing is decided.
function Decide({ asked, tell }: { asked: PendingApproval; tell: Teller }) {
  const dryRun = useHealthStore((state) => state.health?.dry_run === true)
  const approving = useAsyncAction(useApprove(), {
    fallback: 'The write was not approved. Try again.',
    done: (approved) => withWarning(doneWords(asked), approved.warning),
    onStart: tell.clear,
    onDone: tell.say,
  })
  const rejecting = useAsyncAction(useReject(), {
    fallback: 'The write was not rejected. Try again.',
    done: () =>
      asked.write === 'mergePullRequest'
        ? 'Rejected: nothing was merged.'
        : 'Rejected: nothing was posted.',
    onStart: tell.clear,
    onDone: tell.say,
  })
  const running = approving.state === 'running' || rejecting.state === 'running'

  if (dryRun) {
    return (
      <p className="text-sm text-muted-foreground">
        Deciding is held back: workflow was started with{' '}
        <code className="font-mono">--dry-run</code>.
      </p>
    )
  }

  return (
    <div className="flex flex-col gap-item">
      <div className="flex flex-wrap gap-item">
        <Button
          variant="primary"
          size="sm"
          held={running}
          onClick={() => {
            void approving.run(asked)
          }}
        >
          {asked.write === 'mergePullRequest' ? 'Approve and merge' : 'Approve and post'}
        </Button>
        <Button
          variant="secondary"
          size="sm"
          held={running}
          onClick={() => {
            void rejecting.run(asked)
          }}
        >
          Reject
        </Button>
      </div>
      {approving.state === 'error' ? <Failure>{approving.error}</Failure> : null}
      {rejecting.state === 'error' ? <Failure>{rejecting.error}</Failure> : null}
    </div>
  )
}
