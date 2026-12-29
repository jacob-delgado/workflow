import { useState } from 'react'
import type { UseQueryResult } from '@tanstack/react-query'
import type { Repositories } from '@/api/generated/types.gen.ts'
import { useSnapshotStore } from '@/api/snapshot.ts'
import { useRepositories } from '@/features/repositories/repositoriesApi.ts'
import { useFocusOnMount } from '@/lib/focus.ts'
import { useUiStore } from '@/shell/uiStore.ts'
import type { ConfigRead } from './configApi.ts'

// Awaited is a switch the stream reported while Settings was open, until the
// configuration and where the server works, read again after it, answer: the
// directory left, the revision of the file the form was showing and the file
// and section of it that applied there, and when each read last answered
// before.
interface Awaited {
  left: string
  revision: string | undefined
  applied: Applied | undefined
  answered: number
  placed: number
}

// Followed is where Settings stands over the switches the stream reports:
// where the server works, the switch awaiting its read, the form's generation,
// which a read of another file ends, and the directory whose unsaved edits
// that read dropped, or null.
interface Followed {
  here: string | undefined
  awaited: Awaited | null
  form: number
  left: string | null
}

// useReadAfterSwitch follows a switch made in another tab or the terminal's
// interface while Settings is open, whose configuration is read again in
// place. A read of the same revision, where the same file and section apply,
// keeps the form and its edits: a revision is a digest of the file's bytes,
// not of its path, so a copy of the file reads the same, and the file where
// the server works tells the two apart; and the one home file holds a section
// for each repository, which the key where the server works names. A read of
// another revision, of another file or section, or either read refused, ends
// the form, and says so when it held unsaved edits,
// which were for the directory left. form keys the form, left is the
// directory whose edits were dropped, and checking says the reads that settle
// it are still out, which a save waits for, since it would write the form's
// edits over a file they may not have been made for.
export function useReadAfterSwitch(query: UseQueryResult<ConfigRead>) {
  const here = useSnapshotStore((state) => state.snapshot?.here)
  const unsaved = useUiStore((state) => state.unsaved)
  const place = useRepositories()
  const [followed, setFollowed] = useState<Followed>({ here, awaited: null, form: 0, left: null })

  // Set while rendering, as React has state follow what it reads, so the frame
  // that draws the read after a switch is the one that keeps or ends the form.
  const read = { query, place }
  const next =
    here === followed.here ? afterRead(followed, read, unsaved) : switched(followed, here, read)
  if (next !== followed) {
    setFollowed(next)
  }

  return { form: next.form, left: next.left, checking: next.awaited !== null }
}

// Reads are the reads a switch is followed by: the configuration, and where
// the server works, with the file and section that apply there.
interface Reads {
  query: UseQueryResult<ConfigRead>
  place: UseQueryResult<Repositories>
}

// answeredAt is when the read last answered, with what it read or a refusal.
function answeredAt(query: UseQueryResult): number {
  return Math.max(query.dataUpdatedAt, query.errorUpdatedAt)
}

// Applied is the configuration file that applies where the server works and
// the key of its section that applies there, empty where none does.
interface Applied {
  config: string
  section: string
}

// appliedOf is the file and section that apply where the server works, as its
// read last answered them, or undefined when none has: a switch lets go of
// what was read before it, so a read refused after one leaves none.
function appliedOf(place: UseQueryResult<Repositories>): Applied | undefined {
  const here = place.data?.here
  return here === undefined ? undefined : { config: here.config, section: here.repository_key }
}

// sameApplied says whether the file and section that applied before a
// switch, known, are those that apply after it.
function sameApplied(before: Applied | undefined, after: Applied | undefined): boolean {
  return (
    before !== undefined &&
    after !== undefined &&
    before.config === after.config &&
    before.section === after.section
  )
}

// switched is where Settings stands once the server works in here: awaiting
// the reads again of the configuration and of where the server works, unless
// it worked nowhere before, or works nowhere now. A switch made while another
// is still awaited keeps the directory, revision, file and section the form
// was over, since the reads that answered between the two were of a directory
// it never showed.
function switched(followed: Followed, here: string | undefined, read: Reads): Followed {
  const left = followed.here
  if (left === undefined || here === undefined) {
    return { ...followed, here, awaited: null }
  }

  const { query, place } = read
  const over = followed.awaited ?? {
    left,
    revision: query.data?.revision,
    applied: appliedOf(place),
  }
  const awaited = {
    left: over.left,
    revision: over.revision,
    applied: over.applied,
    answered: answeredAt(query),
    placed: answeredAt(place),
  }

  return { ...followed, here, awaited }
}

// afterRead is where Settings stands once the reads awaited settle whether the
// form is over the same file: the same form, or a new one over another file or
// a refusal, saying so when the form held unsaved edits. Until then, nothing
// changes.
function afterRead(followed: Followed, read: Reads, unsaved: boolean): Followed {
  const { awaited } = followed
  if (awaited === null) {
    return followed
  }

  const verdict = verdictOn(awaited, read)
  if (verdict === 'awaiting') {
    return followed
  }

  const moved = verdict === 'moved'

  return {
    ...followed,
    awaited: null,
    form: moved ? followed.form + 1 : followed.form,
    left: moved && unsaved ? awaited.left : null,
  }
}

// Verdict is what the reads after a switch say of the file the form was over:
// still awaiting them, the same file, or another file or a refusal.
type Verdict = 'awaiting' | 'same' | 'moved'

// verdictOn is what the reads after the switch awaited say. The first answer
// after the switch is the read it sent, which cancels any read still out when
// it went. A configuration of another revision, or refused, has moved at once,
// while the form over it still stands; one of the same revision waits for
// where the server works, whose file and section tell the same file from a
// copy, and one repository's section from another's.
function verdictOn(awaited: Awaited, { query, place }: Reads): Verdict {
  if (answeredAt(query) <= awaited.answered) {
    return 'awaiting'
  }
  if (query.isError || query.data?.revision !== awaited.revision) {
    return 'moved'
  }
  if (answeredAt(place) <= awaited.placed) {
    return 'awaiting'
  }

  return sameApplied(awaited.applied, appliedOf(place)) ? 'same' : 'moved'
}

// EditsLeft says the form's unsaved edits were for the directory a switch made
// elsewhere left, and were dropped with its file. It takes the focus, which
// went with the form it was in.
export function EditsLeft({ left }: { left: string | null }) {
  return left === null ? null : <EditsLeftSaid key={left} left={left} />
}

function EditsLeftSaid({ left }: { left: string }) {
  const said = useFocusOnMount<HTMLParagraphElement>()

  return (
    <p
      ref={said}
      role="status"
      tabIndex={-1}
      className="rounded-md border border-warning/40 bg-warning-surface px-3 py-2 text-sm"
    >
      Your unsaved changes were for {left}, which the server has left, so they were dropped.
    </p>
  )
}
