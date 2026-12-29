import { useId, useState } from 'react'
import { type Control, type UseFormRegister, useForm, useWatch } from 'react-hook-form'
import { apiErrorMessage, problemCode } from '@/api/apiError.ts'
import type {
  CredentialStore,
  SetupOffer,
  SetupPlace,
  SetupPlaceName,
  SetupRequest,
  SetupResult,
} from '@/api/generated/types.gen.ts'
import { useHealthStore } from '@/api/health.ts'
import { Button } from '@/lib/Button.tsx'
import { Input } from '@/lib/Field.tsx'
import { Failure, Reading, Unread, useShownRefusal } from '@/lib/Status.tsx'
import { type AsyncState, refusalOf, useAsyncAction } from '@/lib/useAsyncAction.ts'
import { LabeledInput } from '@/lib/WriteForm.tsx'
import { useSetUp, useSetupOffer } from './setupApi.ts'

// What each place means for where the file applies.
const placeWords: Record<SetupPlaceName, string> = {
  repository: 'This repository: it applies in every directory in it.',
  home: 'Your home directory: it applies everywhere.',
}

// SetupValues are the setup form's answers.
type SetupValues = Omit<SetupRequest, 'keep_unchecked'>

// The services whose address and token setup asks for and checks.
type Service = 'Jira' | 'Confluence'

// Where service's token goes, by where credentials are kept here: no choice
// is offered, since the keychain keeps it wherever there is one.
function tokenKeptWords(store: CredentialStore, service: Service): string {
  const kept: Record<CredentialStore, string> = {
    keychain: `Kept in your keychain, for ${service}'s address; the file holds none.`,
    secret_service: `Kept in your keyring, for ${service}'s address; the file holds none.`,
    files: 'Kept in the file, readable only by you: there is no keychain here.',
  }

  return kept[store]
}

// SetupArea is Settings where no configuration file applies: the questions
// `workflow config init` asks, once where the file may go is read.
export function SetupArea({ onWritten }: { onWritten: (result: SetupResult) => void }) {
  const query = useSetupOffer()
  const refusal = useShownRefusal(query.error, query.isPending)

  if (refusal !== null) {
    return (
      <Unread
        reason={apiErrorMessage(refusal, 'Where the file can go could not be read.')}
        refusals={query.errorUpdateCount}
        retrying={query.isFetching}
        onRetry={() => {
          void query.refetch()
        }}
      />
    )
  }

  if (query.data === undefined) {
    return <Reading>Reading where the file can go…</Reading>
  }

  return <SetupForm offer={query.data} onWritten={onWritten} />
}

// SetupForm asks where the file goes, then Jira's address and token, and
// Confluence's, each checked with its service before anything is written and
// kept in the keychain where there is one, and a Slack webhook; then writes
// the file, which the server works with from then on.
function SetupForm({
  offer,
  onWritten,
}: {
  offer: SetupOffer
  onWritten: (result: SetupResult) => void
}) {
  const headingId = useId()
  const { register, handleSubmit, control } = useForm<SetupValues>({
    defaultValues: {
      place: offer.places[0]?.place ?? 'repository',
      jira_base_url: '',
      jira_token: '',
      confluence_base_url: '',
      confluence_token: '',
      webhook_url: '',
    },
  })
  const answers = useWatch({ control })
  const setUp = useSetUp()
  // The answers a check refused, which Write it anyway writes unchecked:
  // from a write the check refused until a write is refused for another
  // reason. It is offered only while the form still holds them, since an
  // answer changed since was never checked, and the refusal goes with the
  // offer, being of answers the form no longer holds; a refused write anyway
  // leaves it offered, so it keeps the focus it was pressed with beside the
  // reason.
  const [refused, setRefused] = useState<SetupValues | null>(null)
  const anyway = refused !== null && sameAnswers(refused, answers) ? refused : null
  const outdated = refused !== null && anyway === null
  const write = useAsyncAction(
    async (values: SetupValues, keepUnchecked: boolean) => {
      try {
        onWritten(await setUp({ ...values, keep_unchecked: keepUnchecked }))
      } catch (caught) {
        if (!keepUnchecked) {
          setRefused(problemCode(caught) === 'check_failed' ? values : null)
        }
        throw caught
      }
    },
    { fallback: 'The file was not written. Try again — your answers are still in the form.' },
  )

  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-block">
      <div className="flex flex-col gap-item">
        <h2 id={headingId} className="text-base font-semibold">
          Set up workflow
        </h2>
        <p className="text-sm text-muted-foreground">
          No .workflow.json applies here yet. Answer what workflow config init asks, and workflow
          writes the file and works with it. Leave a question blank to skip it.
        </p>
      </div>
      <form
        aria-labelledby={headingId}
        onSubmit={(event) => {
          void handleSubmit((values) => write.run(values, false))(event)
        }}
        className="flex flex-col gap-section"
      >
        <PlaceChoice places={offer.places} register={register} />
        {serviceQuestions.map((asked) => (
          <ServiceQuestions
            key={asked.service}
            asked={asked}
            register={register}
            store={offer.credential_store}
          />
        ))}
        <SlackQuestion register={register} />
        <SetupWrite
          places={offer.places}
          control={control}
          state={write.state}
          error={outdated ? '' : refusalOf(write)}
          anyway={anyway !== null}
          onKeepAnyway={() => {
            if (anyway !== null) {
              void write.run(anyway, true)
            }
          }}
        />
      </form>
    </section>
  )
}

// Register is the setup form's own register, which each part is handed to
// put its fields in the form.
type Register = UseFormRegister<SetupValues>

// sameAnswers reports that the form's answers are still those checked.
function sameAnswers(checked: SetupValues, answers: Partial<SetupValues>): boolean {
  return (Object.keys(checked) as (keyof SetupValues)[]).every(
    (question) => answers[question] === checked[question],
  )
}

// PlaceChoice asks where the file goes, saying where each place applies.
function PlaceChoice({ places, register }: { places: SetupPlace[]; register: Register }) {
  return (
    <fieldset className="flex flex-col gap-group">
      <legend className="mb-group text-base font-semibold">Where the file goes</legend>
      {places.map((place) => (
        <label key={place.place} className="flex items-start gap-item text-sm">
          <input type="radio" value={place.place} className="mt-1" {...register('place')} />
          <span className="flex min-w-0 flex-col">
            <span className="break-all">{place.shown}</span>
            <span className="text-xs text-muted-foreground">{placeWords[place.place]}</span>
          </span>
        </label>
      ))}
    </fieldset>
  )
}

// ServiceQuestion is what the form asks of a service: the fields its address
// and token go in, an address it could be, and what leaving it out leaves.
interface ServiceQuestion {
  service: Service
  address: 'jira_base_url' | 'confluence_base_url'
  token: 'jira_token' | 'confluence_token'
  example: string
  leftOut: string
}

// The services asked about, in the order config init asks.
const serviceQuestions: ServiceQuestion[] = [
  {
    service: 'Jira',
    address: 'jira_base_url',
    token: 'jira_token',
    example: 'https://jira.example.com',
    leftOut: "the forge's issues are the tracker then",
  },
  {
    service: 'Confluence',
    address: 'confluence_base_url',
    token: 'confluence_token',
    example: 'https://wiki.example.com',
    leftOut: 'workflow reads no pages then',
  },
]

// ServiceQuestions ask for a service's address and token, saying where the
// token is kept.
function ServiceQuestions({
  asked,
  register,
  store,
}: {
  asked: ServiceQuestion
  register: Register
  store: CredentialStore
}) {
  const { service } = asked

  return (
    <fieldset className="flex flex-col gap-group">
      <legend className="mb-group text-base font-semibold">{service}</legend>
      <LabeledInput
        label="Address"
        hint={`Such as ${asked.example}. Blank leaves ${service} out; ${asked.leftOut}.`}
      >
        {(id, hintId) => (
          <Input id={id} type="url" aria-describedby={hintId} {...register(asked.address)} />
        )}
      </LabeledInput>
      <LabeledInput
        label="Personal access token"
        hint={`Checked with ${service} before anything is written. ${tokenKeptWords(store, service)}`}
      >
        {(id, hintId) => (
          <Input
            id={id}
            type="password"
            autoComplete="off"
            aria-describedby={hintId}
            {...register(asked.token)}
          />
        )}
      </LabeledInput>
    </fieldset>
  )
}

// SlackQuestion asks for a Slack incoming webhook, saved unchecked.
function SlackQuestion({ register }: { register: Register }) {
  return (
    <fieldset className="flex flex-col gap-group">
      <legend className="mb-group text-base font-semibold">Slack</legend>
      <LabeledInput
        label="Incoming webhook URL"
        hint="Saved unchecked: a webhook cannot be checked without posting. Blank posts with your Slack user token; run workflow slack login for it."
      >
        {(id, hintId) => (
          <Input
            id={id}
            type="password"
            autoComplete="off"
            aria-describedby={hintId}
            {...register('webhook_url')}
          />
        )}
      </LabeledInput>
    </fieldset>
  )
}

interface SetupWriteProps {
  places: SetupPlace[]
  control: Control<SetupValues>
  state: AsyncState
  error: string
  anyway: boolean
  onKeepAnyway: () => void
}

// SetupWrite is the write, named for the file it writes — or, under
// --dry-run, that it is held back.
function SetupWrite({ places, control, state, error, anyway, onKeepAnyway }: SetupWriteProps) {
  const dryRun = useHealthStore((health) => health.health?.dry_run === true)
  const [place, jira, confluence] = useWatch({
    control,
    name: ['place', 'jira_base_url', 'confluence_base_url'],
  })
  const chosen = places.find((each) => each.place === place)

  if (dryRun) {
    return (
      <p className="text-sm text-muted-foreground">
        Writing the file is held back while workflow runs with --dry-run.
      </p>
    )
  }

  return (
    <WriteControls
      act={`Write ${chosen?.shown ?? '.workflow.json'}`}
      busy={busyWords(state, checked({ Jira: jira, Confluence: confluence }))}
      error={error}
      offersAnyway={anyway}
      onKeepAnyway={onKeepAnyway}
    />
  )
}

// checked are the services the write checks a token with: each whose address
// is given.
function checked(addresses: Record<Service, string>): Service[] {
  return (Object.keys(addresses) as Service[]).filter((service) => addresses[service].trim() !== '')
}

// busyWords is what the write says while it runs: which services are being
// asked, when any is, or that the file is being written; null while it is not
// running.
function busyWords(state: AsyncState, checking: Service[]): string | null {
  if (state !== 'running') {
    return null
  }

  return checking.length > 0 ? `Checking with ${checking.join(' and ')}…` : 'Writing…'
}

interface WriteControlsProps {
  act: string
  busy: string | null
  error: string
  offersAnyway: boolean
  onKeepAnyway: () => void
}

// WriteControls are the write, what stopped the last one, and, when a
// service's check is what stopped it, writing it anyway.
function WriteControls({ act, busy, error, offersAnyway, onKeepAnyway }: WriteControlsProps) {
  return (
    <div className="flex flex-col items-start gap-item">
      <Button variant="primary" type="submit" held={busy !== null}>
        {busy ?? act}
      </Button>
      {error === '' ? null : <Failure>{error}</Failure>}
      {offersAnyway ? (
        <Button variant="secondary" held={busy !== null} onClick={onKeepAnyway}>
          Write it anyway
        </Button>
      ) : null}
    </div>
  )
}
