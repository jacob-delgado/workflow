import type { Place } from '@/api/generated/types.gen.ts'
import { CodeValue } from '@/lib/Meta.tsx'

// WorkingIn is where the server works, drawn as the answer to "relative to
// what it changes": the repository it is in, then the path within it, muted,
// as one path; origin and the configuration that applies beneath.
export function WorkingIn({ place }: { place: Place }) {
  return (
    <section aria-labelledby="working-in" className="flex flex-col gap-item">
      <h2 id="working-in" className="text-base font-semibold">
        Working in
      </h2>
      <p className="font-mono text-lg wrap-anywhere">
        {place.root === '' ? (
          <span className="font-semibold">{place.shown}</span>
        ) : (
          <>
            <span className="font-semibold">{place.root_shown}</span>
            {place.within === '' ? null : (
              <span className="text-muted-foreground">/{place.within}</span>
            )}
          </>
        )}
      </p>
      <PlaceFacts place={place} />
    </section>
  )
}

// PlaceFacts are origin and the configuration of a place, in a list of
// terms, after saying it is in no repository where it is not: inside one,
// the path above already names it.
function PlaceFacts({ place }: { place: Place }) {
  return (
    <dl className="grid grid-cols-[max-content_minmax(0,1fr)] gap-x-group gap-y-tight text-sm">
      {place.root === '' ? (
        <>
          <dt className="text-muted-foreground">Repository</dt>
          <dd>None: this directory is in no repository</dd>
        </>
      ) : null}
      <dt className="text-muted-foreground">Origin</dt>
      <CodeValue value={place.origin} />
      {place.base === undefined ? null : (
        <>
          <dt className="text-muted-foreground">Base</dt>
          <CodeValue value={place.base} />
        </>
      )}
      <dt className="text-muted-foreground">Configuration</dt>
      <dd>
        {place.config === '' ? (
          'None, so the defaults apply'
        ) : (
          <>
            <span className="font-mono">{place.config}</span>
            {place.repository_key === '' ? null : (
              <>
                <span className="text-muted-foreground">, section </span>
                <span className="font-mono">{place.repository_key}</span>
              </>
            )}
          </>
        )}
      </dd>
    </dl>
  )
}
