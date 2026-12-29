import { renderHook, waitFor } from '@testing-library/react'
import { beforeEach, vi } from 'vitest'
import { apiErrorMessage } from '@/api/apiError.ts'
import {
  addTask,
  assignIssue,
  changeStatus,
  completeTask,
  getActivity,
  getAnnouncement,
  getChangeDiff,
  getCheckLog,
  getConfig,
  getDirectories,
  getHealth,
  getHookSetup,
  getIssue,
  getKeys,
  getLocalData,
  getMergeMethods,
  getPeople,
  getPullRequestDraft,
  getPullRequestText,
  getRepoGroups,
  getRepositories,
  getSlackGroups,
  getSlackMembers,
  handOverAgentSession,
  listAgentSessions,
  listHooks,
  listReviews,
  listStatusChanges,
  listTasks,
  listViews,
  logWork,
  previewBranchIssue,
  revokeAgentSession,
  updateConfig,
} from '@/api/generated/sdk.gen.ts'
import { useEventStream, useSnapshotStore } from '@/api/snapshot.ts'
import { linkIssue, unlinkIssue } from '@/features/branch/branchIssueApi.ts'
import { commitChanges } from '@/features/branch/commitApi.ts'
import { startRun, stopRun, writeHookSetup } from '@/features/branch/gitRunApi.ts'
import { pushBranch } from '@/features/branch/pushApi.ts'
import {
  discardFile,
  stageEverything,
  stageFile,
  unstageFile,
} from '@/features/branch/stagingApi.ts'
import { checkoutBranch } from '@/features/issues/checkoutApi.ts'
import { startWork, startWorkInWorktree } from '@/features/issues/startWorkApi.ts'
import { announce, announceWhenCIPasses, stopWaiting } from '@/features/messaging/announceApi.ts'
import { savePerson } from '@/features/messaging/slackApi.ts'
import { openFolderDialog } from '@/features/repositories/repositoriesApi.ts'
import { linkOnIssue, moveToReview } from '@/features/review/followUpApi.ts'
import { openPr } from '@/features/review/openPrApi.ts'
import {
  editPull,
  finishBranch,
  mergePull,
  rerunChecks,
} from '@/features/review/reviewWritesApi.ts'
import { postSummary } from '@/features/summary/summaryApi.ts'
import { mockConfig } from './mockConfig.ts'
import { mockSnapshot } from './mockSnapshot.ts'

// The mockup's server stands in for workflow's: it answers the API's routes,
// in the contract's shapes, from the mockup's data, and pushes the mock
// snapshot down the event stream, so every section fills with no backend.

// installed is the mockup's server as a page load installs it, over network,
// which gets every request the server does not answer.
async function installed(
  network = vi.fn<typeof fetch>(() => Promise.reject(new TypeError('no network'))),
) {
  vi.stubGlobal('fetch', network)
  vi.stubGlobal('EventSource', globalThis.EventSource)
  const { installMockServer } = await import('./mockServer.ts')
  installMockServer()

  return network
}

// Each test meets the mockup as a page load finds it, before any write.
beforeEach(() => {
  vi.resetModules()
})

test("the mockup's stream pushes its snapshot, live, for the view asked", async () => {
  // Arrange
  await installed()

  // Act
  renderHook(() => {
    useEventStream('Team bugs', vi.fn())
  })

  // Assert
  await waitFor(() => {
    expect(useSnapshotStore.getState().status).toBe('live')
  })
  const { snapshot, view } = useSnapshotStore.getState()
  expect({ branch: snapshot?.branch.name, view }).toEqual({
    branch: mockSnapshot.branch.name,
    view: 'Team bugs',
  })
})

test('a write pushes the open stream a frame', async () => {
  // Arrange
  await installed()
  renderHook(() => {
    useEventStream(null, vi.fn())
  })
  await waitFor(() => {
    expect(useSnapshotStore.getState().status).toBe('live')
  })
  const before = useSnapshotStore.getState().snapshot

  // Act
  await pushBranch()

  // Assert
  await waitFor(() => {
    expect(useSnapshotStore.getState().snapshot).not.toBe(before)
  })
})

test("a write's frame counts it, as the server numbers each write", async () => {
  // Arrange
  await installed()
  renderHook(() => {
    useEventStream(null, vi.fn())
  })
  await waitFor(() => {
    expect(useSnapshotStore.getState().status).toBe('live')
  })

  // Act
  await pushBranch()

  // Assert
  expect(useSnapshotStore.getState().snapshot?.writes).toBe(1)
})

test("a run's end is counted after its start, and its frame counts both", async () => {
  // Arrange
  await installed()
  renderHook(() => {
    useEventStream(null, vi.fn())
  })
  await waitFor(() => {
    expect(useSnapshotStore.getState().status).toBe('live')
  })

  // Act
  await startRun({ kind: 'rebase' }, vi.fn())

  // Assert
  expect(useSnapshotStore.getState().snapshot?.writes).toBe(2)
})

// liveStream opens the mockup's stream, live once its first frame came.
async function liveStream() {
  renderHook(() => {
    useEventStream(null, vi.fn())
  })
  await waitFor(() => {
    expect(useSnapshotStore.getState().status).toBe('live')
  })
}

// heldShown is the held announcement the last frame shows: its id and state.
function heldShown() {
  const held = useSnapshotStore.getState().snapshot?.queued_announcement

  return held === undefined ? undefined : { id: held.id, state: held.state }
}

test("the mockup's frames show an announcement held for CI waiting", async () => {
  // Arrange
  await installed()
  await liveStream()

  // Act
  await announceWhenCIPasses('#releases', 'octocat opened #7')

  // Assert
  await waitFor(() => {
    expect(heldShown()).toEqual({ id: 1, state: 'waiting' })
  })
})

test("the mockup's frames show a held announcement stopped", async () => {
  // Arrange
  await installed()
  await liveStream()
  await announceWhenCIPasses('#releases', 'octocat opened #7')

  // Act
  await stopWaiting()

  // Assert
  await waitFor(() => {
    expect(heldShown()).toEqual({ id: 1, state: 'stopped' })
  })
})

test("the mockup's frames show a held announcement announced once one goes now", async () => {
  // Arrange
  await installed()
  await liveStream()
  await announceWhenCIPasses('#releases', 'octocat opened #7')

  // Act
  await announce('#releases', 'octocat opened #7')

  // Assert
  await waitFor(() => {
    expect(heldShown()).toEqual({ id: 1, state: 'announced' })
  })
})

test('the mockup refuses to stop an announcement when none waits', async () => {
  // Arrange
  await installed()

  // Act
  const stopped = stopWaiting()

  // Assert
  await expect(stopped).rejects.toMatchObject({ code: 'conflict', status: 409 })
})

// held is an announcement held until CI passes on the mockup's pull request.
const held = { id: 1, state: 'waiting', channel: '#dev-workflow', pull: 128 } as const

test("a spec scripts what the mockup's stream shows next", async () => {
  // Arrange
  await installed()
  await liveStream()

  // Act
  window.mockStream?.show({ queued_announcement: held })

  // Assert
  await waitFor(() => {
    expect(useSnapshotStore.getState().snapshot?.queued_announcement).toEqual(held)
  })
})

test('what a spec scripted stays in the frame a later write pushes', async () => {
  // Arrange
  await installed()
  await liveStream()
  window.mockStream?.show({ queued_announcement: held })

  // Act
  await pushBranch()

  // Assert
  const frame = useSnapshotStore.getState().snapshot
  expect({ held: frame?.queued_announcement, writes: frame?.writes }).toEqual({ held, writes: 1 })
})

test("the mockup's desktop folder dialog chooses the favorite web", async () => {
  // Arrange
  await installed()

  // Act
  const chosen = await openFolderDialog()

  // Assert
  expect(chosen).toEqual({ dir: '/home/ana/src/web', shown: '~/src/web' })
})

test('each agent session the mockup hands over has an id of its own, after a revoke too', async () => {
  // Arrange
  await installed()
  const grant = { name: 'claude', tier: 'read' } as const
  await handOverAgentSession({ body: grant, throwOnError: true })
  const { data: before } = await listAgentSessions({ throwOnError: true })
  await revokeAgentSession({ path: { id: before.sessions[0]?.id ?? '' }, throwOnError: true })

  // Act
  await handOverAgentSession({ body: grant, throwOnError: true })

  // Assert
  const { data: after } = await listAgentSessions({ throwOnError: true })
  const ids = after.sessions.map((each) => each.id)
  expect(new Set(ids).size).toBe(ids.length)
})

test('the mockup is a writable build', async () => {
  // Arrange
  await installed()

  // Act
  const { data } = await getHealth({ throwOnError: true })

  // Assert
  expect(data).toEqual({
    version: 'mockup',
    dry_run: false,
    forge_kind: 'github',
    forge_noun: 'pull request',
    forge_sigil: '#',
    folder_dialog: true,
  })
})

test.each<[string, () => Promise<{ response: Response }>]>([
  ['the configuration', () => getConfig({ throwOnError: true })],
  ['the views', () => listViews({ throwOnError: true })],
  ['an issue', () => getIssue({ path: { key: 'PROJ-412' }, throwOnError: true })],
  [
    'its status changes',
    () => listStatusChanges({ path: { key: 'PROJ-412' }, throwOnError: true }),
  ],
  [
    "a period's activity",
    () => getActivity({ query: { from: '2026-09-14', to: '2026-09-18' }, throwOnError: true }),
  ],
  ['the last working day', () => getActivity({ throwOnError: true })],
  ['the repositories', () => getRepositories({ throwOnError: true })],
  ['a directory', () => getDirectories({ query: { path: '/home/ana/src' }, throwOnError: true })],
  ['where it works', () => getDirectories({ throwOnError: true })],
  ['the review queue', () => listReviews({ throwOnError: true })],
  ['the tasks', () => listTasks({ throwOnError: true })],
  ['the local data', () => getLocalData({ throwOnError: true })],
  ['the people', () => getPeople({ throwOnError: true })],
  ["the repository's groups", () => getRepoGroups({ throwOnError: true })],
  [
    "a channel's members",
    () => getSlackMembers({ query: { channel: '#releases' }, throwOnError: true }),
  ],
  ['the user groups', () => getSlackGroups({ throwOnError: true })],
  ['the announcement', () => getAnnouncement({ throwOnError: true })],
  ['the keys', () => getKeys({ throwOnError: true })],
  ['the pull request it would open', () => getPullRequestDraft({ throwOnError: true })],
  ["the pull request's text", () => getPullRequestText({ throwOnError: true })],
  ['the merge offer', () => getMergeMethods({ throwOnError: true })],
  ["a check's log", () => getCheckLog({ path: { id: '7' }, throwOnError: true })],
  ['a diff', () => getChangeDiff({ query: { path: 'internal/a.go' }, throwOnError: true })],
  ['the lefthook offer', () => getHookSetup({ throwOnError: true })],
  ['the hooks lefthook configures', () => listHooks({ throwOnError: true })],
  ["a link's preview", () => previewBranchIssue({ query: { key: '#7' }, throwOnError: true })],
])("the mockup reads %s in the contract's shape", async (_, read) => {
  // Arrange
  await installed()

  // Act
  const { response } = await read()

  // Assert
  expect(response.status).toBe(200)
})

test.each<[string, () => Promise<unknown>, Record<string, unknown>]>([
  [
    'a commit',
    () => commitChanges({ type: 'fix', subject: 'redact tokens' }),
    { head: 'd4e5f6a7' },
  ],
  ['a push', () => pushBranch(), { ahead: 0 }],
  ['a check-out', () => checkoutBranch('feat/PROJ-418'), { name: 'feat/PROJ-418' }],
  ['starting work', () => startWork('PROJ-401', true), { name: 'feat/PROJ-401', upstream: '' }],
  [
    'starting work in a worktree',
    () => startWorkInWorktree('PROJ-401', true),
    { branch: 'feat/PROJ-401', shown: '~/src/api-feat-PROJ-401' },
  ],
  ['linking the branch', () => linkIssue('#7', false), { issue_link: '7' }],
  ['unlinking it', () => unlinkIssue(), { issue_link: '' }],
  ['writing the lefthook offer', () => writeHookSetup(true), { scripts: 1 }],
  ['an announcement', () => announce('#releases', 'octocat opened #7'), { channel: '#releases' }],
  [
    'an edited announcement',
    () => announce('#releases', 'octocat opened #7', undefined, 'Review #7, please'),
    { channel: '#releases', text: 'Review #7, please' },
  ],
  [
    'an announcement held for CI',
    () => announceWhenCIPasses('#releases', 'octocat opened #7'),
    { held: true, channel: '#releases' },
  ],
  [
    'opening the pull request',
    () => openPr({ title: 'fix: redact tokens', base: 'main', draft: true }),
    { pull: { number: 42, title: 'fix: redact tokens', draft: true } },
  ],
  [
    'an edit of the pull request',
    () => editPull('fix: mask tokens', 'Why'),
    { title: 'fix: mask tokens' },
  ],
  ['a merge', () => mergePull('squash'), { state: 'merged' }],
  ['finishing the branch', () => finishBranch(), { name: 'main', commits: [] }],
  ['a re-run', () => rerunChecks(), { reran: true }],
  [
    'posting the summary',
    () => postSummary('2026-09-14', '2026-09-18', 'Did things', ''),
    { destination: 'the channel its webhook is bound to', text: 'Did things' },
  ],
  [
    'a status change',
    async () =>
      (
        await changeStatus({
          path: { key: 'PROJ-412' },
          body: { transition_id: '11', fields: [] },
          throwOnError: true,
        })
      ).data,
    { key: 'PROJ-412', status: 'Blocked' },
  ],
  [
    'an assignment',
    async () =>
      (
        await assignIssue({
          path: { key: 'PROJ-412' },
          body: { assignee: ' Ana ' },
          throwOnError: true,
        })
      ).data,
    { assignee: 'Ana' },
  ],
  [
    'logged work',
    async () =>
      (await logWork({ path: { key: 'PROJ-412' }, body: { time_spent: '1h' }, throwOnError: true }))
        .data,
    { time_spent: '1h' },
  ],
  [
    'a task added',
    async () => (await addTask({ body: { line: 'Water the plants' }, throwOnError: true })).data,
    { available: true },
  ],
])('the mockup answers %s as the server would', async (_, write, expected) => {
  // Arrange
  await installed()

  // Act
  const answered = await write()

  // Assert
  expect(answered).toMatchObject(expected)
})

test.each<[string, () => Promise<void>]>([
  ['staging a file', () => stageFile('internal/a.go')],
  ['unstaging one', () => unstageFile('internal/a.go')],
  ['staging everything', () => stageEverything()],
  ['a discard', () => discardFile('internal/a.go')],
  ['a stop', () => stopRun()],
  ['a link on the issue', () => linkOnIssue('PROJ-412')],
  ['a move to review', () => moveToReview('PROJ-412')],
])('the mockup takes %s', async (_, write) => {
  // Arrange
  await installed()

  // Act & Assert
  await expect(write()).resolves.toBeUndefined()
})

test('the mockup streams a run that passes, line by line', async () => {
  // Arrange
  await installed()
  const lines: string[] = []

  // Act
  const ended = await startRun({ kind: 'hook', hook: 'pre-commit' }, (event) => {
    if (event.line !== undefined) {
      lines.push(event.line)
    }
  })

  // Assert
  expect(ended.state).toBe('succeeded')
  expect(lines).toHaveLength(2)
})

test('the mockup titles a hook run by the hook it runs', async () => {
  // Arrange
  await installed()

  // Act
  const ended = await startRun({ kind: 'hook', hook: 'pre-push' }, () => undefined)

  // Assert
  expect(ended.title).toBe('pre-push')
})

test('a link the mockup refuses says why, as the server words it', async () => {
  // Arrange
  await installed()

  // Act
  const caught: unknown = await savePerson({
    owner: 'ben',
    slack_id: 'S0POD',
    not_on_slack: false,
  }).catch((refused: unknown) => refused)

  // Assert
  expect(apiErrorMessage(caught, 'fallback')).toBe(
    'a team links to a Slack user group, and a person to a Slack user',
  )
})

test('a link the mockup keeps reads back', async () => {
  // Arrange
  await installed()
  await savePerson({ owner: 'ben', slack_id: 'U0BEN', not_on_slack: false })

  // Act
  const { data } = await getPeople({ throwOnError: true })

  // Assert
  expect(data.owners.find((owner) => owner.owner === 'ben')).toMatchObject({ state: 'linked' })
})

test('a configuration the mockup saves reads back, at a new revision', async () => {
  // Arrange
  await installed()
  const before = await getConfig({ throwOnError: true })
  const changed = { ...mockConfig, jira: { ...mockConfig.jira, base_url: 'https://jira.example' } }
  await updateConfig({ body: changed, throwOnError: true })

  // Act
  const after = await getConfig({ throwOnError: true })

  // Assert
  expect(after.data.jira.base_url).toBe('https://jira.example')
  expect(after.response.headers.get('ETag')).not.toBe(before.response.headers.get('ETag'))
})

test.each([
  ['soon', 'not a duration such as "20s"'],
  ['0s', 'must be more than zero'],
  ['-1m', 'must be more than zero'],
  ['9s', 'must be at least 10s'],
  ['9999ms', 'must be at least 10s'],
])('the mockup refuses a CI interval of %j as the server does: %s', async (interval, reason) => {
  // Arrange
  await installed()
  const changed = { ...mockConfig, timing: { ...mockConfig.timing, ci_interval: interval } }

  // Act
  const { error, response } = await updateConfig({ body: changed })

  // Assert
  expect(response?.status).toBe(422)
  expect(error).toMatchObject({
    code: 'unprocessable',
    fields: [
      {
        key: 'timing.ci_interval',
        detail: `invalid timing: ${reason}: ${JSON.stringify(interval)}`,
      },
    ],
  })
  const { data } = await getConfig({ throwOnError: true })
  expect(data.timing.ci_interval).toBe(mockConfig.timing.ci_interval)
})

test('the mockup refuses a long run of numbered units that ends in no unit at once', async () => {
  // Arrange
  await installed()
  const interval = `${'99h'.repeat(28)}!`
  const changed = { ...mockConfig, timing: { ...mockConfig.timing, ci_interval: interval } }
  const started = performance.now()

  // Act
  const { response } = await updateConfig({ body: changed })

  // Assert
  expect(response?.status).toBe(422)
  expect(performance.now() - started).toBeLessThan(1000)
})

test("the mockup's done answers the task done beside a list that no longer holds it", async () => {
  // Arrange
  await installed()
  const { data: listed } = await listTasks({ throwOnError: true })
  const linked = listed.tasks.find((task) => task.issue_key === 'PROJ-408')

  // Act
  const { data } = await completeTask({ path: { uuid: linked?.uuid ?? '' }, throwOnError: true })

  // Assert
  expect(data.done).toMatchObject({ uuid: linked?.uuid, status: 'completed', state: 'completed' })
  expect(data.tasks.map((task) => task.uuid)).not.toContain(linked?.uuid)
  expect(data.tasks.map((task) => task.ranks.urgency).toSorted()).toEqual([0, 1, 2])
})

test('a prefix narrows the directories the mockup lists to the names starting with it', async () => {
  // Arrange
  await installed()

  // Act
  const { data } = await getDirectories({
    query: { path: '/home/ana/src', prefix: 'w' },
    throwOnError: true,
  })

  // Assert
  expect(data.entries.map((entry) => entry.name)).toEqual(['web'])
})

test('the mockup narrows by a prefix in any case, as the server does', async () => {
  // Arrange
  await installed()

  // Act
  const { data } = await getDirectories({
    query: { path: '/home/ana/src', prefix: 'W' },
    throwOnError: true,
  })

  // Assert
  expect(data.entries.map((entry) => entry.name)).toEqual(['web'])
})

test('a request the mockup does not answer goes on to the network', async () => {
  // Arrange
  const network = await installed(vi.fn<typeof fetch>(() => Promise.resolve(Response.json({}))))

  // Act
  await fetch('/api/config/setup')

  // Assert
  expect(network.mock.calls.map(([asked]) => new URL((asked as Request).url).pathname)).toEqual([
    '/api/config/setup',
  ])
})
