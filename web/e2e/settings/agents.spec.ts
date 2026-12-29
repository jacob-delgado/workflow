import type { Page } from '@playwright/test'
import type { AgentSession } from '../../src/api/generated/types.gen.ts'
import { openSection } from '../support/cockpit.ts'
import { expect, test } from '../support/fixtures.ts'

// Settings' Agent sessions area: the live sessions listed, one handed over
// with the file it went to said, and one revoked behind a confirm step. The
// flows run on the hermetic build, whose answers this spec gives and
// records; the area's layout at every width and theme is the sections
// spec's, and its confirm step the layout and axe specs'.

const claude = {
  id: 'ABCDEFGHJK',
  name: 'claude',
  tier: 'notify',
  projects: ['PROJ'],
  forge_issues: false,
  expires: '2026-12-28T18:00:00Z',
} satisfies AgentSession

const file = '/run/user/1000/workflow/agent-HANDEDOVER.json'

// answersSessions answers the agent sessions from a run holding live, which
// a hand-over adds to and a revoke takes from, and returns each request's
// method, path and body, in order.
async function answersSessions(page: Page, live: AgentSession[]): Promise<string[]> {
  const asked: string[] = []
  let sessions = live
  await page.route('**/api/agent-sessions**', (route) => {
    const request = route.request()
    const { pathname } = new URL(request.url())
    asked.push(`${request.method()} ${pathname} ${request.postData() ?? ''}`.trim())
    if (request.method() === 'POST') {
      const session = { ...claude, id: 'HANDEDOVER', name: 'cursor', tier: 'read' } as const
      sessions = [...sessions, session]

      return route.fulfill({ status: 201, json: { session, file } })
    }
    if (request.method() === 'DELETE') {
      sessions = sessions.filter((each) => !pathname.endsWith(each.id))

      return route.fulfill({ status: 204 })
    }

    return route.fulfill({ json: { sessions } })
  })

  return asked
}

// opensAgentSessions opens Settings and waits for its Agent sessions area.
// The hermetic build reads no configuration, so the form above says so; the
// area reads, hands over and revokes on its own, below it.
async function opensAgentSessions(page: Page): Promise<void> {
  await page.goto('/')
  await openSection(page, 'Settings')
  await expect(page.getByRole('region', { name: 'Agent sessions' })).toBeVisible()
}

test('hands an agent session over, says which file holds it, and lists it', async ({ page }) => {
  // Arrange
  const asked = await answersSessions(page, [])
  await opensAgentSessions(page)
  await page.getByRole('textbox', { name: 'Name' }).fill('cursor')
  await page.getByRole('combobox', { name: 'Tier' }).selectOption('read')

  // Act
  await page.getByRole('button', { name: 'Hand over' }).click()

  // Assert
  await expect(page.getByRole('status').filter({ hasText: file })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Revoke cursor…' })).toBeVisible()
  expect(asked).toContain(
    'POST /api/agent-sessions {"name":"cursor","tier":"read","hours":8,"forge_issues":false}',
  )
})

test('revokes an agent session once confirmed', async ({ page }) => {
  // Arrange
  const asked = await answersSessions(page, [claude])
  await opensAgentSessions(page)
  await page.getByRole('button', { name: 'Revoke claude…' }).click()
  const question = page.getByRole('group', { name: 'Revoke claude?' })
  await expect(question).toBeFocused()

  // Act
  await question.getByRole('button', { name: 'Revoke' }).click()

  // Assert
  await expect(page.getByRole('status').filter({ hasText: 'Revoked claude.' })).toBeVisible()
  await expect(page.getByText(/No agent session is live/)).toBeVisible()
  expect(asked).toContain('DELETE /api/agent-sessions/ABCDEFGHJK')
})

test('Cancel revokes nothing', async ({ page }) => {
  // Arrange
  const asked = await answersSessions(page, [claude])
  await opensAgentSessions(page)
  await page.getByRole('button', { name: 'Revoke claude…' }).click()

  // Act
  await page
    .getByRole('group', { name: 'Revoke claude?' })
    .getByRole('button', { name: 'Cancel' })
    .click()

  // Assert
  await expect(page.getByRole('button', { name: 'Revoke claude…' })).toBeFocused()
  expect(asked.filter((each) => each.startsWith('DELETE'))).toEqual([])
})
