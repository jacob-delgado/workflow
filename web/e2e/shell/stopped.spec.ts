import type { Request } from '@playwright/test'
import { expect, snapshotWith, test } from '../support/fixtures.ts'

// A tab left open once its run stops hands its session to nothing that
// listens at its address next: it asks whatever answers there to prove it
// holds the session first, and one that cannot is handed nothing, and the
// tab forgets the session and says the run has stopped.

// session is what the address the run printed carries.
const session = 'RUN-SESSION-2026'

// presents reports a request that carries the session, as a bearer or in
// its address.
function presents(request: Request): boolean {
  return JSON.stringify(request.headers()).includes(session) || request.url().includes(session)
}

test('a tab whose run stopped presents its session to nothing that answers next', async ({
  page,
}) => {
  // Arrange
  let asked = false
  const handedOver: string[] = []
  await page.route('**/api/events**', (route) =>
    route.fulfill({
      contentType: 'text/event-stream',
      body: `event: snapshot\ndata: ${JSON.stringify(snapshotWith())}\n\n`,
    }),
  )
  // What listens at the address once the run has stopped answers the proof
  // as it can, without the session.
  await page.route('**/api/proof**', (route) => {
    asked = true

    return route.fulfill({ json: { proof: '0'.repeat(64) } })
  })
  await page.route('**/api/**', (route, request) => {
    if (asked && presents(request)) {
      handedOver.push(request.url())
    }

    return route.fallback()
  })

  // Act
  await page.goto(`/#session=${session}`)

  // Assert
  await expect(page.getByRole('status').filter({ hasText: 'Disconnected' })).toContainText(
    'has stopped',
  )
  expect(asked).toBe(true)
  expect(handedOver).toEqual([])
  expect(await page.evaluate(() => sessionStorage.getItem('workflow-session'))).toBeNull()
})
