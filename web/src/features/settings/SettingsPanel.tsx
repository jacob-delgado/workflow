import { type ReactNode, type SubmitEvent, useEffect, useId, useRef, useState } from 'react'
import {
  FormProvider,
  type Path,
  type UseFormReset,
  type UseFormReturn,
  type UseFormSetError,
  type UseFormSetFocus,
  useForm,
} from 'react-hook-form'
import type { UseQueryResult } from '@tanstack/react-query'
import { apiErrorMessage, problemCode } from '@/api/apiError.ts'
import type { Config, RefusedSetting, SetupResult } from '@/api/generated/types.gen.ts'
import { useFocusOnMount } from '@/lib/focus.ts'
import { resultGround, useOutcome } from '@/lib/Outcome.tsx'
import { Reading, Unread, useShownRefusal } from '@/lib/Status.tsx'
import { refusalOf, useAsyncAction } from '@/lib/useAsyncAction.ts'
import { cn, contentMeasure } from '@/lib/utils.ts'
import { sectionHeadingId } from '@/shell/sections.ts'
import {
  changedSinceRead,
  type ConfigRead,
  refusedSettings,
  useConfigRead,
  useReloadConfig,
  useSaveConfig,
} from './configApi.ts'
import { useAskedSave } from './DropsHeld.tsx'
import { LeaveUnsaved } from './LeaveUnsaved.tsx'
import { useRepositories } from '@/features/repositories/repositoriesApi.ts'
import { EditsLeft, useReadAfterSwitch } from './SwitchedAway.tsx'
import { AgentsArea } from './agents/AgentsArea.tsx'
import { LocalData } from './people/LocalData.tsx'
import { PeopleAndGroups } from './people/PeopleAndGroups.tsx'
import { configOf, formValues, type SettingsValues } from './formValues.ts'
import { type Removal, RemovalsContext, stored, without } from './removal.ts'
import { firstSection, sectionOf, SettingsSections } from './SettingsSections.tsx'
import { type HeldRefusal, heldRefusals, refusedPaths } from './settingsRefusals.ts'
import { changedPaths, SaveBar } from './SaveBar.tsx'
import { SetupArea } from './SetupForm.tsx'

// SettingsPanel is the configuration form a section at a time, with the areas
// that save on their own rather than with the file — people and groups, the
// local data and the agent sessions — as sections of their own. Until the
// file is read, it is why it is not, or the setup that writes a first one,
// above those three areas.
export function SettingsPanel() {
  return <ConfigArea />
}

// OwnSaves is why the configuration form is not shown, above the areas that
// save on their own, which do not wait for the file.
function OwnSaves({ children }: { children: ReactNode }) {
  return (
    <div className={cn('flex flex-col gap-section', contentMeasure)}>
      {children}
      <PeopleAndGroups />
      <LocalData />
      <AgentsArea />
    </div>
  )
}

// ConfigArea is the configuration form, once the file is read, or why it is
// not — or, where no file applies, the setup that writes a first one, and once
// it has, what it wrote above the form. A switch made elsewhere that brings
// another file ends the form, saying so over any unsaved edits it held.
function ConfigArea() {
  const query = useConfigRead()
  // A Try again is swapped for the form it loads, so the form takes the focus the
  // Try again had rather than letting it fall to the page.
  const [retried, setRetried] = useState(false)
  const [setUp, setSetUp] = useState<SetupResult | null>(null)
  const refusal = useShownRefusal(query.error, query.isPending)
  const switched = useReadAfterSwitch(query)
  // The section that applies here is the one the form edits, so the form
  // first waits for where the server works to be read, or refused, which
  // leaves none. A switch lets go of that read; the form keeps the key it
  // was seeded with until the switch is settled.
  const place = useRepositories()
  const sectionKey = useSectionKey(place.data?.here.repository_key)
  const placed = useOnceTrue(!place.isPending)

  if (query.isError && problemCode(query.error) === 'not_found') {
    return (
      <OwnSaves>
        <EditsLeft left={switched.left} />
        <SetupArea onWritten={setSetUp} />
      </OwnSaves>
    )
  }

  // A refusal met since Settings opened stands, with its Try again, until a
  // read answers.
  if (refusal !== null && query.isFetchedAfterMount) {
    return (
      <OwnSaves>
        <EditsLeft left={switched.left} />
        <Unread
          reason={apiErrorMessage(refusal, 'The configuration could not be read.')}
          refusals={query.errorUpdateCount}
          retrying={query.isFetching}
          onRetry={() => {
            setRetried(true)
            void query.refetch()
          }}
        />
      </OwnSaves>
    )
  }

  // Settings opens on a fresh read rather than on the cached one: a form seeded
  // from a read the file has moved on from would only learn so on its save.
  if (query.data === undefined || stillReading(query) || !placed) {
    return (
      <OwnSaves>
        <Reading>Reading the configuration…</Reading>
      </OwnSaves>
    )
  }

  return (
    <div className="flex flex-col gap-section">
      {setUp === null ? null : <SetUpSaid result={setUp} />}
      <EditsLeft left={switched.left} />
      <ConfigForm
        key={switched.form}
        read={query.data}
        sectionKey={sectionKey}
        takesFocus={retried}
        checking={switched.checking}
      />
    </div>
  )
}

// stillReading says the read Settings opens on is still out: it opens on a
// fresh read rather than on the cached one.
function stillReading(query: UseQueryResult<ConfigRead>): boolean {
  return query.isFetching && !query.isFetchedAfterMount
}

// useSectionKey is key, the section's key where the server works, or while
// it is unknown, the last it was known to be, or empty where it has never been
// known. It follows key while rendering, as React has state follow what it
// reads.
function useSectionKey(key: string | undefined): string {
  const [known, setKnown] = useState(key)
  if (key !== undefined && key !== known) {
    setKnown(key)
  }

  return key ?? known ?? ''
}

// useOnceTrue is whether happened has been true on any render so far.
function useOnceTrue(happened: boolean): boolean {
  const [once, setOnce] = useState(happened)
  if (happened && !once) {
    setOnce(true)
  }

  return once || happened
}

// SetUpSaid says what a setup wrote, and what is left to do about it. It shows
// only above the file read, which the server answers once it works with the
// file — taking up, on the read, one the setup could not — so it asks for no
// restart. It takes the focus the setup's write had, which went with the setup.
function SetUpSaid({ result }: { result: SetupResult }) {
  const said = useFocusOnMount<HTMLParagraphElement>()
  const parts = [`Wrote ${result.shown}.`]
  if (result.jira_user !== '') {
    parts.push(`Jira knows the token as ${result.jira_user}.`)
  }
  if (result.confluence_user !== '') {
    parts.push(`Confluence knows the token as ${result.confluence_user}.`)
  }
  if (result.keychain) {
    parts.push('Your keychain keeps each credential you gave.')
  }
  if (result.not_ignored) {
    parts.push('git does not ignore it, and it holds credentials: add it to .gitignore.')
  }

  return (
    <p ref={said} role="status" tabIndex={-1} className={resultGround}>
      {parts.join(' ')}
    </p>
  )
}

// ConfigForm edits the configuration a section at a time. It takes focus, on
// Jira's first field, only when it replaces a control that had it — a Try
// again, or a Reload — and otherwise leaves focus where the section change put
// it. A save refused before it is sent, or by the server, marks each setting
// refused beside itself; Show opens the first one's section and focuses it.
// While it holds unsaved edits, a change of section asks first. While a switch
// made elsewhere is checking, Save is held. While an announcement waits for
// CI, a save asks first, since the reopen after it drops the announcement.
function ConfigForm({ read, sectionKey, takesFocus, checking }: ConfigFormProps) {
  // The whole config seeds the form, so every key no fieldset registers — the
  // token commands, the Slack access token and its expiry — rides back
  // unchanged on save rather than being dropped.
  const form = useForm<SettingsValues>({
    defaultValues: formValues(read.config, sectionKey),
    shouldFocusError: false,
  })
  const { register, handleSubmit, reset, control, formState } = form
  const file = useFormFile(read, reset, sectionKey)
  const view = useSectionView(form.setFocus, takesFocus)
  const formId = useId()
  const outcome = useOutcome()
  const save = useSave(file, form.setError, outcome)
  const reload = useReload(file, save.reset, view.show)
  const asked = useAskedSave(save.run)
  const refused = refusedPaths(formState.errors)
  const changed = changedPaths(formState.dirtyFields)
  // The server judges every setting; the form checks only that a list's rows
  // are not named twice. Only the server refuses a list as a whole, which the
  // form does not judge again: its refusal would hold back every save, so it
  // stands only until the next save the form lets through, which the server
  // judges afresh. A save the form holds back is never sent, so each setting
  // the server refused is marked again, though checking the rest took its
  // mark away.
  const submitted = async () => {
    const standing = heldRefusals(formState.errors).filter(({ type }) => type === serverRefusal)
    if (await form.trigger()) {
      form.clearErrors(listRefusals)
    }
    await handleSubmit(
      (values) => asked.submit(values),
      (errors) => {
        const judged = heldBack(standing, errors, form)
        view.show((judged[0] ?? standing[0])?.path ?? 'jira.base_url')
      },
    )()
  }
  const onSubmit = (event: SubmitEvent<HTMLFormElement>) => {
    event.preventDefault()
    void submitted()
  }

  return (
    <RemovalsContext value={file.removals}>
      <FormProvider {...form}>
        <SettingsSections
          section={view.section}
          onSection={view.setSection}
          fields={{ register, control }}
          changed={changed}
          refused={refused}
          form={{
            id: formId,
            noValidate: true,
            'aria-labelledby': sectionHeadingId,
            onSubmit,
          }}
          bar={
            <>
              <LeaveUnsaved unsaved={changed.length} />
              {asked.question}
              <SaveBar
                form={formId}
                unsaved={changed.length}
                toFix={toFix(refused)}
                saving={save.state === 'running'}
                writing={file.writing}
                later={file.later}
                checking={checking}
                said={outcome.said}
                error={save.marked ? '' : refusalOf(save)}
                reload={file.changed ? reload : null}
                onShow={() => {
                  view.show(refused[0] ?? 'jira.base_url')
                }}
                onDiscard={() => {
                  reset()
                  save.reset()
                }}
              />
            </>
          }
        />
      </FormProvider>
    </RemovalsContext>
  )
}

interface ConfigFormProps {
  read: ConfigRead
  // sectionKey is the key of the home file's section that applies where the
  // server works, empty where none does.
  sectionKey: string
  takesFocus: boolean
  // checking says the reads after a switch made elsewhere are still out.
  checking: boolean
}

// heldBack marks what a save held back before it was sent leaves refused:
// each setting the server refused before, as the server judged it, then each
// row the form refuses in errors, the order the form now holds them in. It
// returns the form's own, which the save was held back for, so the focus goes
// to what was just refused rather than to a refusal already said.
function heldBack(
  standing: HeldRefusal[],
  errors: object,
  form: Pick<UseFormReturn<SettingsValues>, 'clearErrors' | 'setError'>,
): HeldRefusal[] {
  const judged = heldRefusals(errors).filter(
    ({ path }) => !standing.some((refusal) => refusal.path === path),
  )
  const held = [...standing, ...judged]
  form.clearErrors()
  for (const { path, type, message } of held) {
    form.setError(path as Path<SettingsValues>, { type, message })
  }

  return judged
}

// toFix is how many settings are refused, and the titles of the sections
// they are in, in the order they were refused.
function toFix(refused: string[]) {
  const sections = refused.map((path) => sectionOf(path)?.title ?? '')

  return { count: refused.length, sections: [...new Set(sections)].filter((title) => title !== '') }
}

// useSectionView is the section shown, and show, which opens the section a
// setting is in and gives that setting the focus once it is drawn: Jira's
// first field, at once, when the form takes the focus as it opens.
function useSectionView(setFocus: UseFormSetFocus<SettingsValues>, takesFocus: boolean) {
  const [section, setSection] = useState(firstSection)
  // The setting last asked to take the focus, and how many times one has been,
  // so asking for the same setting again focuses it again.
  const [focusing, setFocusing] = useState({ path: 'jira.base_url', asked: takesFocus ? 1 : 0 })

  useEffect(() => {
    if (focusing.asked > 0) {
      focusSetting(focusing.path, setFocus)
    }
  }, [focusing, setFocus])

  return {
    section,
    setSection,
    show: (path: string) => {
      setSection(sectionOf(path)?.id ?? firstSection)
      setFocusing(({ asked }) => ({ path, asked: asked + 1 }))
    },
  }
}

// focusSetting gives a setting the focus: a field itself, and a list refused
// as a whole its first control — its first row's first field, or, with no
// rows, its Add — since the form registers no field at a list's own path.
function focusSetting(path: string, setFocus: UseFormSetFocus<SettingsValues>) {
  const list = path.endsWith('.root') ? path.slice(0, -'.root'.length) : null
  if (list === null) {
    setFocus(path as Path<SettingsValues>)

    return
  }

  document.getElementById(list)?.querySelector<HTMLElement>('input, button')?.focus()
}

// useReload is Reload: it swaps the edits for the file as it is now and clears
// the refusal, taking the Reload button away, so the focus it had goes to the
// form, at show.
function useReload(
  file: ReturnType<typeof useFormFile>,
  clearRefusal: () => void,
  show: (path: string) => void,
) {
  const reloadConfig = useReloadConfig()

  return useAsyncAction(
    async () => {
      file.seed(await reloadConfig(), { keepEdits: false })
      file.setChanged(false)
      clearRefusal()
      show('jira.base_url')
    },
    { fallback: 'The configuration could not be read. Try Reload again.' },
  )
}

// useSave is Save: it writes the form's values over the file, and marks each
// setting a refusal names beside itself. marked says every setting the last
// refusal named was marked, so its reason need not be said again below the
// bar.
function useSave(
  file: ReturnType<typeof useFormFile>,
  setError: UseFormSetError<SettingsValues>,
  outcome: ReturnType<typeof useOutcome>,
) {
  const [marked, setMarked] = useState(false)
  const save = useAsyncAction(
    async (values: SettingsValues) => {
      setMarked(false)
      try {
        await file.write(() => configOf(values), { keepEdits: false })
      } catch (caught) {
        setMarked(markRefused(refusedSettings(caught), setError))
        throw caught
      }
    },
    {
      fallback: 'The configuration was not saved. Try again — your edits are still in the form.',
      done: () => 'Saved.',
      onStart: outcome.clear,
      onDone: outcome.say,
    },
  )

  return { ...save, marked }
}

// serverRefusal is the kind of refusal the form holds for a setting the
// server refused.
const serverRefusal = 'server'

// The lists the form edits a row at a time, which a refusal marks as a whole.
const lists = new Set(['jira.views', 'jira.headers', 'branch.prefixes', 'messaging.channels'])

// listRefusal is where the form holds a refusal of a list as a whole.
function listRefusal(list: string): Path<SettingsValues> {
  return `${list}.root` as Path<SettingsValues>
}

// listRefusals are where the form holds a refusal of each list.
const listRefusals = [...lists].map(listRefusal)

// markRefused marks each refused setting a section shows beside itself, and
// reports whether there were any and every one was marked. A setting is shown
// when it is a list, or a field whose control, which takes its path as its id,
// is drawn; one no section shows, such as the access token's expiry, is left
// to the refusal's own reason.
function markRefused(settings: RefusedSetting[], setError: UseFormSetError<SettingsValues>) {
  const shown = settings.filter(
    ({ key }) =>
      sectionOf(key) !== undefined && (lists.has(key) || document.getElementById(key) !== null),
  )
  for (const { key, detail } of shown) {
    const path = lists.has(key) ? listRefusal(key) : (key as Path<SettingsValues>)
    setError(path, { type: serverRefusal, message: detail })
  }

  return settings.length > 0 && shown.length === settings.length
}

// Seeding is how a read or a write is taken up: in place of the form's edits,
// or under them, leaving them as they are, and so each refusal of them too.
interface Seeding {
  keepEdits: boolean
}

// useFormFile is the form's hold on the file it edits: the revision its
// values stand for — the read that seeded it, then each write and each reload,
// which a write names so the server refuses it over a change the form has not
// seen, unless that change lands between the server's check and its write —
// the configuration as last read or written, and whether the last write was
// refused because the file changed since: the refusal Reload, not another
// write, answers. Its writes go one at a time, each made of the file as the
// one before it left it and naming the revision that one wrote, so a Save and
// a removal in one tab never refuse each other as a change the form has not
// seen; writing says one is out, and later that the last one was written
// while the server could not reopen with it. A removal writes the file as read without
// the credential, and takes up what it wrote under the form's edits.
function useFormFile(read: ConfigRead, reset: UseFormReset<SettingsValues>, sectionKey: string) {
  const [seeded, setSeeded] = useState(read.config)
  const [changed, setChanged] = useState(false)
  const [writes, setWrites] = useState(0)
  const [later, setLater] = useState(false)
  const latest = useRef(read)
  const turn = useRef<Promise<void>>(Promise.resolve())
  const saveConfig = useSaveConfig()
  const seed = (next: ConfigRead, { keepEdits }: Seeding) => {
    reset(formValues(next.config, sectionKey), {
      keepDirtyValues: keepEdits,
      keepErrors: keepEdits,
    })
    latest.current = next
    setSeeded(next.config)
  }
  const send = async (config: Config, seeding: Seeding) => {
    try {
      const saved = await saveConfig(config, latest.current.revision)
      seed(saved, seeding)
      setChanged(false)
      setLater(!saved.reopened)
    } catch (caught) {
      setChanged(changedSinceRead(caught))
      throw caught
    }
  }
  // write makes the configuration written of the file as the write before it
  // left it, once that one has answered.
  const write = (written: (stood: Config) => Config, seeding: Seeding) => {
    setWrites((out) => out + 1)
    const sent = turn.current.then(() => send(written(latest.current.config), seeding))
    turn.current = sent.catch(() => undefined)

    return sent.finally(() => {
      setWrites((out) => out - 1)
    })
  }

  return {
    changed,
    setChanged,
    seed,
    write,
    writing: writes > 0,
    later,
    removals: {
      holds: (removal: Removal) => stored(seeded, removal),
      remove: (removal: Removal) => write((stood) => without(stood, removal), { keepEdits: true }),
    },
  }
}
