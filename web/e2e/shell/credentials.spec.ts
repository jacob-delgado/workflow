import { height, pinTheme, themes, widths } from '../support/cockpit.ts'
import { expect, snapshotWith, streams, test } from '../support/fixtures.ts'
import { expectReachableAndClean } from '../support/reachable.ts'

// The shell's banner of the credentials a keychain leaves ignored: drawn,
// one line a source with what to do about it, while the snapshot names any,
// reachable and clean at every width in both themes; and not drawn while it
// names none.

// keepJira is what the server says to do about a source of the Jira token.
const keepJira = 'Keep it with `workflow secret set jira`, then remove it from there.'

// ignoring is a frame from a Mac whose files and environment name sources of
// a credential the keychain ignores, a repository's path long enough to wrap.
const ignoring = snapshotWith({
  credentials: {
    store: 'keychain',
    ignored: [
      { where: 'home_file', file: '~/.workflow.json', what: 'jira.token', fix: keepJira },
      {
        where: 'repository_file',
        file: '~/src/a-repository-with-a-rather-long-name/.workflow.json',
        what: 'jira.token_env',
        fix: keepJira,
      },
      {
        where: 'environment',
        what: '$GITHUB_TOKEN',
        fix: 'Keep it with `workflow secret set forge`, then unset it.',
      },
    ],
  },
})

for (const theme of themes) {
  for (const width of widths) {
    test(`the ignored credentials fit ${String(width)} px in the ${theme} theme, reachable and clean`, async ({
      page,
    }) => {
      // Arrange
      await pinTheme(page, theme)
      await page.emulateMedia({ reducedMotion: 'reduce' })
      await page.setViewportSize({ width, height })
      await streams(page, ignoring)

      // Act
      await page.goto('/')

      // Assert
      const banner = page.getByRole('status', { name: 'Ignored credentials' })
      const kept = 'Keep it with workflow secret set jira, then remove it from there.'
      await expect(banner.getByRole('listitem')).toHaveText([
        `jira.token in ~/.workflow.json: ${kept}`,
        `jira.token_env in ~/src/a-repository-with-a-rather-long-name/.workflow.json: ${kept}`,
        '$GITHUB_TOKEN in the environment: Keep it with workflow secret set forge, then unset it.',
      ])
      await expect(banner).toContainText('the macOS keychain alone')
      await expectReachableAndClean(page)
    })
  }
}

test('no banner is drawn while nothing is ignored', async ({ page }) => {
  // Arrange
  await streams(page, snapshotWith())

  // Act
  await page.goto('/')

  // Assert
  // The header dates the last update once a frame has landed: the banner
  // would be drawn by then.
  await expect(page.getByRole('banner').getByText(/^Updated/)).toBeVisible()
  await expect(page.getByRole('status', { name: 'Ignored credentials' })).toHaveCount(0)
})
