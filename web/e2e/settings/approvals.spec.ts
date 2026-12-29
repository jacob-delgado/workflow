import type { Page } from '@playwright/test'
import type { PendingApproval } from '../../src/api/generated/types.gen.ts'
import { openSection } from '../support/cockpit.ts'
import { expect, test } from '../support/fixtures.ts'

// Settings' Approvals area, below the agent sessions: a write an agent
// parked shown whole, approved by the digest of what was shown, or
// rejected. The flows run on the hermetic build, whose answers this spec
// gives and records.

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

// answersApprovals answers the writes waiting from waiting, which a decision
// takes from, and returns each request's method, path and body, in order.
async function answersApprovals(page: Page, waiting: PendingApproval[]): Promise<string[]> {
  const asked: string[] = []
  let parked = waiting
  await page.route('**/api/approvals**', (route) => {
    const request = route.request()
    const { pathname } = new URL(request.url())
    asked.push(`${request.method()} ${pathname} ${request.postData() ?? ''}`.trim())
    const decided = parked.find((each) => pathname.includes(each.id))
    if (request.method() === 'POST' && decided !== undefined) {
      parked = parked.filter((each) => each !== decided)
      const decision = pathname.endsWith('/approve') ? 'approved' : 'rejected'

      return route.fulfill({ json: { ...decided, decision, decided_at: '2026-12-29T10:05:00Z' } })
    }

    return route.fulfill({ json: { approvals: parked } })
  })

  return asked
}

// opensApprovals opens Settings and waits for its Approvals area.
async function opensApprovals(page: Page): Promise<void> {
  await page.goto('/')
  await openSection(page, 'Settings')
  await expect(page.getByRole('region', { name: 'Approvals' })).toBeVisible()
}

test('shows a parked announcement whole and approves it by what was shown', async ({ page }) => {
  // Arrange
  const asked = await answersApprovals(page, [announcement])
  await opensApprovals(page)
  const parked = page.getByRole('article', {
    name: /claude asks to post the announcement of #42 to #dev/,
  })
  await expect(parked.getByLabel('Text to post')).toHaveText(announcement.text)

  // Act
  await parked.getByRole('button', { name: 'Approve and post' }).click()

  // Assert
  await expect(
    page.getByRole('status').filter({ hasText: 'Approved: the announcement went to #dev.' }),
  ).toBeVisible()
  await expect(page.getByText('Nothing waits for your approval.')).toBeVisible()
  expect(asked).toContain('POST /api/approvals/PARKED0001/approve {"digest":"d1g35t"}')
})

test('rejects a parked merge, and nothing is merged', async ({ page }) => {
  // Arrange
  const asked = await answersApprovals(page, [merge])
  await opensApprovals(page)

  // Act
  await page.getByRole('button', { name: 'Reject' }).click()

  // Assert
  await expect(
    page.getByRole('status').filter({ hasText: 'Rejected: nothing was merged.' }),
  ).toBeVisible()
  expect(asked).toContain('POST /api/approvals/PARKED0002/reject')
  expect(asked.some((each) => each.endsWith('/approve'))).toBe(false)
})
