import { useId, useRef, useState } from 'react'
import { apiErrorMessage } from '@/api/apiError.ts'
import type { AgentSession, GrantedTier } from '@/api/generated/types.gen.ts'
import { useHealthStore } from '@/api/health.ts'
import { Button } from '@/lib/Button.tsx'
import { Input, Select } from '@/lib/Field.tsx'
import { LastLook } from '@/lib/LastLook.tsx'
import { OutcomeLine, type Teller, useOutcome } from '@/lib/Outcome.tsx'
import { Failure, Reading, Unread, useShownRefusal } from '@/lib/Status.tsx'
import { useAsyncAction } from '@/lib/useAsyncAction.ts'
import { LabeledInput } from '@/lib/WriteForm.tsx'
import { writtenMoment } from '@/lib/dates.ts'
import { useAgentSessions, useHandOver, useRevoke } from './agentSessionsApi.ts'

// AgentSessions is Settings' Agent sessions area: the sessions handed over to
// programs in this run, each revoked on its own, and the form that hands
// another over. A session's token goes to a file only you can read, never to
// this page.
export function AgentSessions() {
  const headingId = useId()

  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-group">
      <h2 id={headingId} className="text-base font-semibold">
        Agent sessions
      </h2>
      <p className="text-xs text-muted-foreground">
        Hand a program, such as a coding agent, a session of its own: it reads everything, and
        writes only up to the tier you grant, until it expires, you revoke it, or this run of{' '}
        <code className="font-mono">workflow --web</code> stops. Its token goes to a file only you
        can read, never to this page. An announcement, a post or a merge it asks for waits for your
        approval below, and a change to the settings stays yours.
      </p>
      <AgentSessionsBody />
    </section>
  )
}

// AgentSessionsBody is the live sessions and the hand-over, or why the list
// could not be read.
function AgentSessionsBody() {
  const query = useAgentSessions()
  const refusal = useShownRefusal(query.error, query.isPending)
  const dryRun = useHealthStore((state) => state.health?.dry_run === true)
  const outcome = useOutcome()

  if (refusal !== null) {
    return (
      <Unread
        reason={apiErrorMessage(refusal, 'The agent sessions could not be read.')}
        refusals={query.errorUpdateCount}
        retrying={query.isFetching}
        onRetry={() => {
          void query.refetch()
        }}
      />
    )
  }

  if (query.data === undefined) {
    return <Reading>Reading the agent sessions…</Reading>
  }

  return (
    <>
      <Live sessions={query.data.sessions} tell={outcome} />
      {dryRun ? (
        <p className="text-sm text-muted-foreground">
          Handing over is held back: workflow was started with{' '}
          <code className="font-mono">--dry-run</code>, so no agent session is handed over.
        </p>
      ) : (
        <HandOver tell={outcome} />
      )}
      <OutcomeLine said={outcome.said} />
    </>
  )
}

// tierNames are how each tier reads, and what it lets a session write.
const tierNames: Record<GrantedTier, { name: string; reaches: string }> = {
  read: { name: 'Read', reaches: 'changes nothing' },
  local: { name: 'Local', reaches: 'changes only this machine: branches, commits, tasks' },
  notify: { name: 'Notify', reaches: 'writes to the tracker and the forge too' },
}

// Live is a row per live agent session, each with its revoke, and below
// them the last look a revoke asks for, at the list's full width.
function Live({ sessions, tell }: { sessions: AgentSession[]; tell: Teller }) {
  const [confirming, setConfirming] = useState<AgentSession | null>(null)
  const openers = useRef(new Map<string, HTMLButtonElement>())

  if (sessions.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        No agent session is live: none was handed over in this run, or each has ended.
      </p>
    )
  }

  return (
    <div className="flex flex-col gap-item">
      <table aria-label="Live agent sessions" className="w-full table-fixed text-left text-sm">
        <thead className="text-xs text-muted-foreground">
          <tr>
            <th scope="col" className="py-1 font-medium">
              Name
            </th>
            <th scope="col" className="w-20 py-1 font-medium">
              Tier
            </th>
            <th scope="col" className="py-1 font-medium">
              Ends
            </th>
            <th scope="col" className="w-28 py-1 font-medium">
              <span className="sr-only">Revoke</span>
            </th>
          </tr>
        </thead>
        <tbody>
          {sessions.map((session) => (
            <tr key={session.id} className="border-t border-border align-top">
              <td className="py-1 break-words">{session.name}</td>
              <td className="py-1">{tierNames[session.tier].name}</td>
              <td className="py-1">{writtenMoment(new Date(session.expires))}</td>
              <td className="py-1">
                <Button
                  ref={(button) => {
                    setOpener(openers.current, session.id, button)
                  }}
                  variant="secondary"
                  size="sm"
                  onClick={() => {
                    setConfirming(session)
                  }}
                >
                  Revoke {session.name}…
                </Button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {confirming === null ? null : (
        <RevokeConfirm
          session={confirming}
          tell={tell}
          onClose={(revoked) => {
            setConfirming(null)
            if (!revoked) {
              openers.current.get(confirming.id)?.focus()
            }
          }}
        />
      )}
    </div>
  )
}

// setOpener keeps the Revoke button of the session id names, so a Cancel
// hands focus back to it.
function setOpener(
  openers: Map<string, HTMLButtonElement>,
  id: string,
  button: HTMLButtonElement | null,
) {
  if (button === null) {
    openers.delete(id)
  } else {
    openers.set(id, button)
  }
}

interface RevokeConfirmProps {
  session: AgentSession
  tell: Teller
  onClose: (revoked: boolean) => void
}

// RevokeConfirm is the last look before a session is revoked, closed once
// it is, or once it is canceled.
function RevokeConfirm({ session, tell, onClose }: RevokeConfirmProps) {
  const revoke = useRevoke()
  const revoking = useAsyncAction(revoke, {
    fallback: `${session.name} was not revoked. Try again.`,
    done: () => `Revoked ${session.name}.`,
    onStart: tell.clear,
    onDone: (said) => {
      tell.say(said)
      onClose(true)
    },
  })

  return (
    <LastLook
      question={`Revoke ${session.name}?`}
      cost="A program presenting it is refused from now on; a write it made goes on."
      act="Revoke"
      acting="Revoking…"
      write={revoking}
      onAct={() => {
        void revoking.run(session.id)
      }}
      onCancel={() => {
        onClose(false)
      }}
    />
  )
}

// defaultHours is how long an agent session lasts unless you say otherwise.
const defaultHours = 8

// Grant is what the form hands a session over with, as it is typed.
interface Grant {
  name: string
  tier: GrantedTier
  hours: number
}

// Refusals are why the form refuses what is typed, field by field: a name
// left blank, and hours outside what a session may last.
interface Refusals {
  name?: string
  hours?: string
}

// longestHours is the most hours an agent session may last.
const longestHours = 24

// refusalsOf are why grant cannot be handed over as it stands, none when it
// can.
function refusalsOf(grant: Grant): Refusals {
  const fits = Number.isInteger(grant.hours) && grant.hours >= 1 && grant.hours <= longestHours

  return {
    ...(grant.name.trim() === '' ? { name: 'Name the agent session first.' } : {}),
    ...(fits ? {} : { hours: `An agent session lasts from 1 to ${String(longestHours)} hours.` }),
  }
}

// HandOver is the form that hands an agent session over: its name, its tier
// and how many hours it lasts.
function HandOver({ tell }: { tell: Teller }) {
  const [grant, setGrant] = useState<Grant>({ name: '', tier: 'notify', hours: defaultHours })
  const [refused, setRefused] = useState<Refusals>({})
  const handOver = useHandOver()
  const handing = useAsyncAction(handOver, {
    fallback: 'The agent session was not handed over. Try again.',
    done: (handed) =>
      `Handed ${handed.session.name} over, granted ${tierNames[handed.session.tier].name.toLowerCase()}: its file, which only you can read, is ${handed.file}`,
    onStart: tell.clear,
    onDone: tell.say,
  })
  const running = handing.state === 'running'

  return (
    <form
      aria-label="Hand an agent session over"
      noValidate
      className="flex flex-col gap-group"
      onSubmit={(event) => {
        event.preventDefault()
        const refusals = refusalsOf(grant)
        setRefused(refusals)
        if (!running && Object.keys(refusals).length === 0) {
          void handing.run({ ...grant, name: grant.name.trim() })
        }
      }}
    >
      <GrantFields grant={grant} refused={refused} held={running} onGrant={setGrant} />
      {handing.state === 'error' ? <Failure>{handing.error}</Failure> : null}
      <div>
        <Button variant="primary" type="submit" held={running}>
          {running ? 'Handing over…' : 'Hand over'}
        </Button>
      </div>
    </form>
  )
}

interface GrantFieldsProps {
  grant: Grant
  refused: Refusals
  held: boolean
  onGrant: (grant: Grant) => void
}

// GrantFields are the hand-over's fields, each beside why it was refused: the
// name, the tier, which says how far it reaches, and the hours.
function GrantFields({ grant, refused, held, onGrant }: GrantFieldsProps) {
  return (
    <>
      <LabeledInput label="Name" error={refused.name}>
        {(id, _, errorId) => (
          <Input
            id={id}
            error={errorId}
            value={grant.name}
            maxLength={80}
            held={held}
            onChange={(event) => {
              onGrant({ ...grant, name: event.target.value })
            }}
          />
        )}
      </LabeledInput>
      <LabeledInput label="Tier" hint={tierNames[grant.tier].reaches}>
        {(id, hintId) => (
          <Select
            id={id}
            aria-describedby={hintId}
            value={grant.tier}
            held={held}
            onChange={(event) => {
              onGrant({ ...grant, tier: event.target.value as GrantedTier })
            }}
          >
            {(Object.keys(tierNames) as GrantedTier[]).map((each) => (
              <option key={each} value={each}>
                {tierNames[each].name}
              </option>
            ))}
          </Select>
        )}
      </LabeledInput>
      <LabeledInput
        label="Hours"
        hint="From 1 to 24; it ends with this run all the same."
        error={refused.hours}
      >
        {(id, hintId, errorId) => (
          <Input
            id={id}
            aria-describedby={hintId}
            error={errorId}
            type="number"
            min={1}
            max={longestHours}
            value={grant.hours}
            held={held}
            onChange={(event) => {
              onGrant({ ...grant, hours: Number(event.target.value) })
            }}
          />
        )}
      </LabeledInput>
    </>
  )
}
