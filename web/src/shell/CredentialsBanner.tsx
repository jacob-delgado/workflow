import { ShieldAlert } from 'lucide-react'
import { useId } from 'react'
import type { CredentialStore, IgnoredCredential } from '@/api/generated/types.gen.ts'
import { useSnapshotStore } from '@/api/snapshot.ts'

// keptIn is the keychain each store reads credentials from alone, in a
// person's words; the files ignore nothing, so they are never named here.
const keptIn: Record<CredentialStore, string> = {
  keychain: 'the macOS keychain',
  secret_service: 'the Secret Service',
  files: 'the files',
}

// CredentialsBanner says, while the keychain here leaves a credential the
// files or the environment name ignored, each one by what it is and where,
// and how to put that one right, as the server says for its kind; with
// nothing ignored it draws nothing. It is
// derived from the latest snapshot, which the server read as the directory
// was wired, so it holds no state of its own.
export function CredentialsBanner() {
  const credentials = useSnapshotStore((state) => state.snapshot?.credentials)
  const heading = useId()
  const ignored = credentials?.ignored ?? []
  if (ignored.length === 0) {
    return null
  }

  const keychain = credentials?.store === undefined ? 'the keychain' : keptIn[credentials.store]

  return (
    <section
      role="status"
      aria-labelledby={heading}
      className="flex items-start gap-2 border-b border-warning/40 bg-warning-surface px-4 py-2 text-sm"
    >
      <ShieldAlert aria-hidden className="mt-0.5 size-4 shrink-0 text-warning" />
      <div className="flex flex-col gap-tight">
        <p id={heading}>Ignored credentials</p>
        <p>workflow reads credentials from {keychain} alone here, so it ignores these:</p>
        <ul className="list-disc pl-5">
          {ignored.map((source) => (
            <li key={`${source.where} ${source.file ?? ''} ${source.what}`}>
              <IgnoredSource source={source} />
            </li>
          ))}
        </ul>
      </div>
    </section>
  )
}

// IgnoredSource is one source: its key or variable, in where it is, and
// what to do about it.
function IgnoredSource({ source }: { source: IgnoredCredential }) {
  return (
    <>
      <code className="font-mono">{source.what}</code> in {source.file ?? 'the environment'}:{' '}
      <WithCommands text={source.fix} />
    </>
  )
}

// WithCommands is text with each command it puts between backticks drawn as
// code, the backticks dropped: the server's fix names its command so.
function WithCommands({ text }: { text: string }) {
  return text.split('`').map((part, at) =>
    at % 2 === 1 ? (
      <code key={`${String(at)} ${part}`} className="font-mono">
        {part}
      </code>
    ) : (
      part
    ),
  )
}
