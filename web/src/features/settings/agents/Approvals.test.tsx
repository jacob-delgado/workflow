import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { PendingApproval } from '@/api/generated/types.gen.ts'
import { fakeApi } from '@/test/fakeApi.ts'
import { renderWithClient } from '@/test/renderWithClient.tsx'
import { Approvals } from './Approvals.tsx'

const announcement = {
  id: 'PARKED0001',
  write: 'announce',
  surface: 'web',
  actor: 'agent session claude',
  parked_at: '2026-12-29T10:00:00Z',
  expires_at: '2026-12-29T11:00:00Z',
  destination: '#dev',
  channel: '#dev',
  text: 'Ana opened a pull request: https://github.com/acme/api/pull/42\nFix the token leak',
  pull: 42,
  head: '4f1c2e9a7b3d',
  moment: 'ready',
  when_ci_passes: false,
  method: '',
  decision: 'waiting',
  digest: 'd1g35t',
} satisfies PendingApproval

const merge = {
  ...announcement,
  id: 'PARKED0002',
  write: 'mergePullRequest',
  surface: 'mcp',
  actor: 'claude-code',
  destination: '',
  channel: '',
  text: '',
  moment: '',
  method: 'squash',
  digest: 'm3rg3',
} satisfies PendingApproval

// parking answers the list with what still waits, and approves or rejects
// one as asked, recording each request.
function parking(waiting: PendingApproval[]): Request[] {
  let parked = waiting

  const decide = (approval: PendingApproval, decision: 'approved' | 'rejected') => () => {
    parked = parked.filter((each) => each.id !== approval.id)

    return { ...approval, decision, decided_at: '2026-12-29T10:05:00Z' }
  }

  return fakeApi({
    '/api/approvals': () => ({ approvals: parked }),
    [`/api/approvals/${announcement.id}/approve`]: decide(announcement, 'approved'),
    [`/api/approvals/${announcement.id}/reject`]: decide(announcement, 'rejected'),
    [`/api/approvals/${merge.id}/approve`]: decide(merge, 'approved'),
  })
}

test('shows a parked announcement whole, where it would go and who asked', async () => {
  // Arrange
  parking([announcement])

  // Act
  renderWithClient(<Approvals />)

  // Assert
  const asked = await screen.findByRole('article', {
    name: /claude asks to post the announcement of #42 to #dev/,
  })
  expect(within(asked).getByLabelText('Text to post').textContent).toBe(announcement.text)
  expect(within(asked).getByText(/asked on the web/)).toBeTruthy()
})

test('shows which pull request an announcement is of, its moment and the head its CI is read at', async () => {
  // Arrange
  parking([announcement])

  // Act
  renderWithClient(<Approvals />)

  // Assert
  const asked = await screen.findByRole('article', { name: /the announcement of #42/ })
  expect(
    within(asked).getByText(/announces #42 as ready for review, its CI read at 4f1c2e9/),
  ).toBeTruthy()
  expect(within(asked).queryByText(/once CI has passed/)).toBeNull()
})

test('shows an announcement asked for once CI passes waits for it', async () => {
  // Arrange
  parking([{ ...announcement, when_ci_passes: true }])

  // Act
  renderWithClient(<Approvals />)

  // Assert
  const asked = await screen.findByRole('article', { name: /the announcement of #42/ })
  expect(within(asked).getByText(/posts only once CI has passed at 4f1c2e9/)).toBeTruthy()
})

test('shows a parked merge with its pull request, head and method', async () => {
  // Arrange
  parking([merge])

  // Act
  renderWithClient(<Approvals />)

  // Assert
  const asked = await screen.findByRole('article', {
    name: /claude-code asks to merge #42 by squash/,
  })
  expect(within(asked).getByText(/4f1c2e9/)).toBeTruthy()
  expect(within(asked).queryByLabelText('Text to post')).toBeNull()
})

test('says nothing waits when nothing does', async () => {
  // Arrange
  parking([])

  // Act
  renderWithClient(<Approvals />)

  // Assert
  expect(await screen.findByText(/Nothing waits for your approval/)).toBeTruthy()
})

test('approves a write by the digest of what was shown', async () => {
  // Arrange
  const requests = parking([announcement])
  const user = userEvent.setup()
  renderWithClient(<Approvals />)

  // Act
  await user.click(await screen.findByRole('button', { name: 'Approve and post' }))

  // Assert
  expect(await screen.findByText(/Approved: the announcement went to #dev/)).toBeTruthy()
  const approved = requests.find((request) => request.url.endsWith('/approve'))
  expect(await approved?.json()).toEqual({ digest: announcement.digest })
  expect(await screen.findByText(/Nothing waits for your approval/)).toBeTruthy()
})

test('says an approved announcement went though the store could not confirm it', async () => {
  // Arrange
  const unconfirmed = 'The store did not confirm it; it is not offered again.'
  fakeApi({
    '/api/approvals': () => ({ approvals: [announcement] }),
    [`/api/approvals/${announcement.id}/approve`]: () => ({
      ...announcement,
      decision: 'approved',
      decided_at: '2026-12-29T10:05:00Z',
      warning: unconfirmed,
    }),
  })
  const user = userEvent.setup()
  renderWithClient(<Approvals />)

  // Act
  await user.click(await screen.findByRole('button', { name: 'Approve and post' }))

  // Assert
  expect(
    await screen.findByText(`Approved: the announcement went to #dev. ${unconfirmed}`),
  ).toBeTruthy()
})

test('rejects a write, and nothing runs', async () => {
  // Arrange
  const requests = parking([announcement])
  const user = userEvent.setup()
  renderWithClient(<Approvals />)

  // Act
  await user.click(await screen.findByRole('button', { name: 'Reject' }))

  // Assert
  expect(await screen.findByText(/Rejected: nothing was posted/)).toBeTruthy()
  expect(requests.some((request) => request.url.endsWith('/approve'))).toBe(false)
})

test('says why an approval was refused', async () => {
  // Arrange
  fakeApi({
    '/api/approvals': () => ({ approvals: [merge] }),
    [`/api/approvals/${merge.id}/approve`]: () =>
      Response.json(
        {
          type: 'https://jacob-delgado.github.io/workflow/docs/errors/#conflict',
          title: 'Conflict',
          status: 409,
          code: 'conflict',
          detail: "the pull request's branch moved since it was read, so nothing was merged",
        },
        { status: 409, headers: { 'Content-Type': 'application/problem+json' } },
      ),
  })
  const user = userEvent.setup()
  renderWithClient(<Approvals />)

  // Act
  await user.click(await screen.findByRole('button', { name: 'Approve and merge' }))

  // Assert
  expect(await screen.findByText(/branch moved since it was read/)).toBeTruthy()
})
