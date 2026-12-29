import { height, pinTheme, themes, widths } from '../support/cockpit.ts'
import { expect, snapshotWith, streams, test } from '../support/fixtures.ts'
import { expectReachableAndClean } from '../support/reachable.ts'

// The shell's banners of the credentials a keychain leaves ignored and of who
// else can see a credential: each drawn, one line a source or an onlooker
// with what to do about it, while the snapshot names any, reachable and clean
// at every width in both themes; and not drawn while it names none.

// keepJira is what the server says to do about a source of the Jira token.
const keepJira = 'Keep it with `workflow secret set jira`, then remove it from there.'

// ignoring is a frame from a Mac whose home file and environment name sources
// of a credential the keychain ignores, a header's name long enough to wrap.
const ignoring = snapshotWith({
  credentials: {
    store: 'keychain',
    onlookers: [],
    ignored: [
      { where: 'home_file', file: '~/.workflow.json', what: 'jira.token', fix: keepJira },
      {
        where: 'home_file',
        file: '~/.workflow.json',
        what: 'jira.headers.X-A-Gateway-Header-With-A-Rather-Long-Name',
        fix: 'Keep it with `workflow secret set jira-header`, then remove it from there.',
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
        'jira.headers.X-A-Gateway-Header-With-A-Rather-Long-Name in ~/.workflow.json: ' +
          'Keep it with workflow secret set jira-header, then remove it from there.',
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

// watched is a frame from a machine with no keychain, behind a proxy, whose
// home file holds a Jira token.
const watched = snapshotWith({
  credentials: {
    store: 'files',
    ignored: [],
    onlookers: [
      {
        watch: 'proxy',
        where: 'environment',
        what: '$HTTPS_PROXY',
        at: 'proxy.example.com:3128',
        seen:
          '$HTTPS_PROXY, the proxy proxy.example.com:3128, carries each request workflow sends with a ' +
          'credential to a host NO_PROXY does not name, and can read the credential where this machine ' +
          'trusts a certificate the proxy holds.',
        fix:
          "Unset it, or name each service's host in NO_PROXY, with forge.host set to the forge's, " +
          'unless you trust that proxy.',
      },
      {
        watch: 'readable',
        where: 'home_file',
        file: '~/.workflow.json',
        what: 'jira.token',
        seen: 'jira.token in ~/.workflow.json can be read by every program you run as yourself, an agent among them.',
        fix:
          'workflow keeps credentials in a keychain where it finds one; with none here, run a program you do ' +
          'not trust as another user, or in a container.',
      },
    ],
  },
})

for (const theme of themes) {
  for (const width of widths) {
    test(`who else can see a credential fits ${String(width)} px in the ${theme} theme, reachable and clean`, async ({
      page,
    }) => {
      // Arrange
      await pinTheme(page, theme)
      await page.emulateMedia({ reducedMotion: 'reduce' })
      await page.setViewportSize({ width, height })
      await streams(page, watched)

      // Act
      await page.goto('/')

      // Assert
      const banner = page.getByRole('status', { name: 'Who else can see a credential' })
      await expect(banner.getByRole('listitem')).toHaveText([
        /^\$HTTPS_PROXY, the proxy proxy\.example\.com:3128, carries .* unless you trust that proxy\.$/,
        /^jira\.token in ~\/\.workflow\.json can be read .* or in a container\.$/,
      ])
      await expectReachableAndClean(page)
    })
  }
}

test('no banner of who else can see a credential is drawn while there is none', async ({
  page,
}) => {
  // Arrange
  await streams(page, snapshotWith())

  // Act
  await page.goto('/')

  // Assert
  await expect(page.getByRole('banner').getByText(/^Updated/)).toBeVisible()
  await expect(page.getByRole('status', { name: 'Who else can see a credential' })).toHaveCount(0)
})
