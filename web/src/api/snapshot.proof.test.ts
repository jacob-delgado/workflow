import { waitFor } from '@testing-library/react'
import { renderHook } from '@testing-library/react'
import { vi } from 'vitest'
import { FakeEventSource } from '@/test/setup/fakeEventSource.ts'
import { fakeApi } from '@/test/fakeApi.ts'
import { getHealth } from './generated/sdk.gen.ts'
import { sessionStorageKey, useSessionStore } from './session.ts'
import { useEventStream, useSnapshotStore } from './snapshot.ts'

// The session this page was opened with, and the run that made it.
const session = 'RUN-SESSION'

// proofBy is the proof of challenge the run holding token answers.
async function proofBy(token: string, challenge: string): Promise<string> {
  const encoder = new TextEncoder()
  const key = await crypto.subtle.importKey(
    'raw',
    encoder.encode(token),
    { name: 'HMAC', hash: 'SHA-256' },
    false,
    ['sign'],
  )
  const mac = await crypto.subtle.sign(
    'HMAC',
    key,
    encoder.encode(`workflow-session-proof:${challenge}`),
  )

  return Array.from(new Uint8Array(mac), (byte) => byte.toString(16).padStart(2, '0')).join('')
}

// answeringAs answers the proof as the run holding token would.
function answeringAs(token: string): (at: URL) => Promise<{ proof: string }> {
  return async (at) => ({ proof: await proofBy(token, at.searchParams.get('challenge') ?? '') })
}

// openedWithTheSession renders the stream for a page opened with session.
function openedWithTheSession(): void {
  useSessionStore.setState({ token: session })
  sessionStorage.setItem(sessionStorageKey, session)
  renderHook(() => {
    useEventStream(null, vi.fn())
  })
}

test('a dropped stream asks the run to prove it holds the session before presenting it again', async () => {
  // Arrange
  const requests = fakeApi({ '/api/proof': answeringAs(session) })
  openedWithTheSession()

  // Act
  FakeEventSource.latest().emit('error', '')

  // Assert
  await waitFor(() => {
    expect(FakeEventSource.instances).toHaveLength(2)
  })
  const [asked] = requests
  expect(asked?.url).toMatch(/\/api\/proof\?challenge=[0-9a-f]{32}$/)
  expect(asked?.headers.get('Authorization')).toBeNull()
  expect(FakeEventSource.instances[0]?.closed).toBe(true)
  expect(FakeEventSource.latest().url).toBe(`/api/events?session=${session}`)
})

test('whatever answers the address without the proof is handed nothing, and the page forgets its session', async () => {
  // Arrange
  const requests = fakeApi({ '/api/proof': answeringAs('ANOTHER-RUN'), '/api/health': {} })
  openedWithTheSession()

  // Act
  FakeEventSource.latest().emit('error', '')

  // Assert
  await waitFor(() => {
    expect(useSnapshotStore.getState().status).toBe('closed')
  })
  expect(useSnapshotStore.getState().reason).toMatch(/stopped/)
  expect(FakeEventSource.instances).toHaveLength(1)
  expect(useSessionStore.getState().token).toBe('')
  expect(sessionStorage.getItem(sessionStorageKey)).toBeNull()
  await expect(getHealth({ throwOnError: true })).rejects.toThrow(/has stopped/)
  expect(requests.map((request) => new URL(request.url).pathname)).toEqual(['/api/proof'])
})

test('a request made before the run proves itself waits, and goes once it does', async () => {
  // Arrange
  let answerTheProof: (answered: unknown) => void = () => undefined
  const prove = answeringAs(session)
  const requests = fakeApi({
    '/api/proof': (at: URL) =>
      new Promise((resolve) => {
        answerTheProof = () => {
          resolve(prove(at))
        }
      }),
    '/api/health': {},
  })
  openedWithTheSession()
  FakeEventSource.latest().emit('error', '')
  const health = getHealth({ throwOnError: true })
  await waitFor(() => {
    expect(requests).toHaveLength(1)
  })
  const sentBeforeTheProof = requests.length

  // Act
  answerTheProof(undefined)

  // Assert
  await health.catch(() => undefined)
  expect(sentBeforeTheProof).toBe(1)
  expect(requests.map((request) => new URL(request.url).pathname)).toEqual([
    '/api/proof',
    '/api/health',
  ])
})

test('a run that cannot be reached yet is asked again, and the stream opens once it proves itself', async () => {
  // Arrange
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  let reachable = false
  const prove = answeringAs(session)
  fakeApi({
    '/api/proof': (at: URL) => (reachable ? prove(at) : Promise.reject(new TypeError('refused'))),
  })
  openedWithTheSession()
  FakeEventSource.latest().emit('error', '')
  await vi.advanceTimersByTimeAsync(0)

  // Act
  reachable = true
  await vi.advanceTimersByTimeAsync(1000)

  // Assert
  vi.useRealTimers()
  await waitFor(() => {
    expect(FakeEventSource.instances).toHaveLength(2)
  })
  expect(useSessionStore.getState().token).toBe(session)
})

test('whatever answers the address but never proves itself is handed nothing, and the page forgets its session', async () => {
  // Arrange
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
  fakeApi({ '/api/proof': () => new Promise(() => undefined) })
  openedWithTheSession()
  FakeEventSource.latest().emit('error', '')

  // Act
  await vi.advanceTimersByTimeAsync(10_000)

  // Assert
  vi.useRealTimers()
  await waitFor(() => {
    expect(useSnapshotStore.getState().status).toBe('closed')
  })
  expect(useSessionStore.getState().token).toBe('')
  expect(sessionStorage.getItem(sessionStorageKey)).toBeNull()
  expect(FakeEventSource.instances).toHaveLength(1)
})
