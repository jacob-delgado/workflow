import { expect, test } from '@playwright/test'
import { openSection, pinTheme } from '../support/cockpit.ts'
import { heardRefusals, openLive, openServed, printedAddress } from './served.ts'

// The served page runs under the server's content policy, which runs no
// script written into the page or built from a string: the theme is resolved
// before paint by a script of its own, and the parsers compile nothing.
test('the page the server serves loads themed, with nothing its content policy refuses', async ({
  page,
}) => {
  // Arrange
  // The console is heard from the start, so a refusal while the page loads is
  // caught.
  const refusals = await heardRefusals(page)
  await pinTheme(page, 'dark')

  // Act
  // Branch is a section the stream's frames fill.
  await openServed(page)
  await openSection(page, 'Branch')

  // Assert
  // eslint-disable-next-line no-restricted-syntax, playwright/no-raw-locators -- data-theme is the resolved theme itself, the value the pre-paint script sets; no role, name or text carries it
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark')
  expect(refusals).toEqual([])
})

// The address the server prints carries the page's session in its fragment,
// which the browser sends to no server: the page keeps it, takes it out of
// the address bar, and presents it on every request and on the stream.
test('the page takes its session out of the address, and the stream goes live with it', async ({
  page,
}) => {
  // Act
  await openServed(page)

  // Assert
  await expect(page.getByRole('status').filter({ hasText: 'Live' })).toBeVisible()
  await expect(page).toHaveURL(new URL('/', printedAddress()).href)
})

test('a page opened without the session says to open the address the server printed', async ({
  page,
}) => {
  // Act
  // This browser holds no session.
  await page.goto('/')

  // Assert
  await expect(page.getByRole('alert')).toContainText(
    'Open the address workflow --web printed as it started',
  )
})

// The session lives in the tab that opened the printed address: a tab opened
// beside it holds none.
test('another tab opened at the bare address needs the printed address', async ({ page }) => {
  // Arrange
  await openLive(page)

  // Act
  const beside = await page.context().newPage()
  await beside.goto('/')

  // Assert
  await expect(beside.getByRole('alert')).toContainText(
    'Open the address workflow --web printed as it started',
  )
})

// A reload is the same tab, at an address the session was taken out of: the
// tab still holds it.
test('a reload keeps the session', async ({ page }) => {
  // Arrange
  await openLive(page)

  // Act
  await page.reload()

  // Assert
  await expect(page.getByRole('status').filter({ hasText: /^Live$/ })).toBeVisible()
  await expect(page.getByRole('alert')).toHaveCount(0)
})

// The palette and the sheet are Base UI's dialogs, and the page sets them in
// Recursive: neither writes what the content policy refuses, and the face the
// page names is the one the browser drew in.
test('the palette and the sheet open under the content policy, in the page’s own face', async ({
  page,
}) => {
  // Arrange
  const refusals = await heardRefusals(page)
  await openServed(page)
  await openSection(page, 'Branch')

  // Act
  await page.keyboard.press('Control+k')
  await expect(page.getByRole('dialog', { name: 'Command palette' })).toBeVisible()
  await page.keyboard.press('Escape')
  await page.keyboard.press('?')
  await expect(page.getByRole('dialog', { name: 'Keyboard shortcuts' })).toBeVisible()

  // Assert
  expect(refusals).toEqual([])
  expect(
    await page.evaluate(async () => {
      await document.fonts.ready

      return document.fonts.check('16px "Recursive Variable"')
    }),
  ).toBe(true)
})
