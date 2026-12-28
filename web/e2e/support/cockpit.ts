import { expect, type Locator, type Page } from '@playwright/test'
import { themeStorageKey } from '../../src/shell/themeKey.ts'
import { problem } from './fixtures.ts'

// How the specs open the cockpit and its parts: the populated cockpit, the
// first-run setup, a section from the rail and the announcement preview; the
// rail's sections and the populated build's confirm steps; and the themes and
// windows each is held to, both themes at a narrow, a middling and a wide
// window.
export const themes = ['dark', 'light'] as const
export const widths = [640, 1024, 1440] as const
export const height = 900

// sectionsWith are the rail's sections, its labels' accessible names and each
// section's heading: the messaging one is named for the service set up, or
// Messaging where none is.
export function sectionsWith(messaging: string): string[] {
  return [
    'Issues',
    'Branch',
    'Review',
    messaging,
    'Reviews',
    'Tasks',
    'Summary',
    'Repositories',
    'Settings',
  ]
}

// The mockup's messaging service is Slack, so its section is named for it.
export const sectionNames = sectionsWith('Slack')

// confirmSteps are the steps a click opens on the populated build before a
// write goes out: each a group named for what it asks — or a dialog, which Tab
// stays inside — and the controls it adds, which Tab must reach. A step in a
// Settings section other than the one it opens on names its tab.
export const confirmSteps: {
  step: string
  section: string
  tab?: string
  opener: string
  role?: 'group' | 'dialog'
  group: string | RegExp
  adds: string[]
}[] = [
  {
    step: 'push confirmation',
    section: 'Branch',
    opener: 'Push branch',
    group: /^Push /,
    adds: ['Cancel', 'Push'],
  },
  {
    step: 'discard confirmation',
    section: 'Branch',
    opener: 'Discard internal/config/redact.go…',
    group: 'Discard the changes to internal/config/redact.go?',
    adds: ['Cancel', 'Discard'],
  },
  {
    step: 'announcement preview',
    section: 'Slack',
    opener: 'Announce to Slack',
    group: 'Announcement preview',
    // The mockup's announcement tags: an owner to link, and a group to check.
    adds: [
      'Channel',
      'Slack user for ben',
      'ben is not on Slack',
      '@api-reviewers',
      'Cancel',
      'Announce now',
    ],
  },
  {
    step: 'summary preview',
    section: 'Summary',
    opener: 'Post…',
    group: 'Summary preview',
    adds: ['Edit', 'Channel', 'Cancel', 'Post'],
  },
  {
    step: 'forget confirmation in People and groups',
    section: 'Settings',
    tab: 'People and groups',
    opener: 'Forget carla…',
    group: 'Forget carla?',
    adds: ['Cancel', 'Forget'],
  },
  {
    step: 'credential removal in Settings',
    section: 'Settings',
    opener: 'Remove the Jira token…',
    group: 'Remove the Jira token from the file?',
    adds: ['Cancel', 'Remove'],
  },
  {
    step: 'directory dialog',
    section: 'Repositories',
    opener: 'Go to a directory…',
    role: 'dialog',
    group: 'Go to a directory',
    adds: [
      'Up to ~',
      'Up to ~/src',
      'Up to ~/src/api',
      'Directory',
      'Cancel',
      // The footer switches to the row highlighted: the first worktree.
      'Switch to ~/src/api-feat-PROJ-7-rate-limits',
    ],
  },
  {
    step: 'remove confirmation in Local data',
    section: 'Settings',
    tab: 'Local data',
    opener: 'Remove cache…',
    group: 'Remove workflow.db?',
    adds: ['Cancel', 'Remove'],
  },
  {
    step: 'revoke confirmation in Agent sessions',
    section: 'Settings',
    tab: 'Agent sessions',
    opener: 'Revoke claude in web…',
    group: 'Revoke claude in web?',
    adds: ['Cancel', 'Revoke'],
  },
]

// pinTheme saves a theme choice before the app paints, so the whole run is in
// it from the first frame.
export async function pinTheme(page: Page, choice: string): Promise<void> {
  await page.addInitScript(
    ({ key, value }) => {
      window.localStorage.setItem(key, value)
    },
    { key: themeStorageKey, value: choice },
  )
}

// openCockpit opens the populated cockpit in a theme in a window of a size,
// with the checked-out issue's detail open beside, or under, the list. The
// theme is pinned before the app paints, and motion is reduced, so nothing is
// caught mid-transition. The detail has settled once its comment box has the
// Markdown bar the configuration turns on, the mockup's and the demo's alike:
// the box waits for that read behind a Reading status, then draws with its
// bar.
export async function openCockpit(
  page: Page,
  size: { width: number; height: number },
  theme: string,
): Promise<void> {
  await pinTheme(page, theme)
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.setViewportSize(size)
  await page.goto('/')
  await workedIssue(page).click()
  await expect(page.getByRole('link', { name: /open in jira/i })).toBeVisible()
  await expect(page.getByRole('tablist', { name: 'Comment' })).toBeVisible()
}

// workedIssue is the populated build's checked-out issue, PROJ-412, as its
// row in the Issues list, named from its key on: the header's chip for a
// started task tracking it, as the mock's is, carries the issue's summary
// too, though the demo's task is never started.
export function workedIssue(page: Page): Locator {
  return page.getByRole('button', { name: /^PROJ-412 .*redact tokens in/i })
}

// noFile answers the page as a server with no configuration file: the
// configuration not found, and a setup offered in the repository or the home
// directory, the keychain keeping the token.
const noFile = problem(
  'not_found',
  'no .workflow.json applies where the server works; set one up in Settings',
)

// openFirstRun opens Settings in a theme in a window of a size, on a server
// with no configuration file, where it sets one up.
export async function openFirstRun(
  page: Page,
  size: { width: number; height: number },
  theme: string,
): Promise<void> {
  await pinTheme(page, theme)
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.setViewportSize(size)
  await page.route('**/api/config', (route) => route.fulfill(noFile))
  await page.route('**/api/config/setup', (route) =>
    route.fulfill({
      json: {
        needed: true,
        places: [
          {
            place: 'repository',
            path: '/home/ana/src/api/.workflow.json',
            shown: '~/src/api/.workflow.json',
          },
          {
            place: 'home',
            path: '/home/ana/.workflow.json',
            shown: '~/.workflow.json',
          },
        ],
        credential_store: 'keychain',
      },
    }),
  )
  await page.goto('/')
  await openSection(page, 'Settings')
  await expect(page.getByRole('form', { name: 'Set up workflow' })).toBeVisible()
}

// readings are the "Reading …" status lines a section shows while a read of
// its own is in flight. Every read says one (web/src/lib/Status.tsx), and the
// controls it fills in draw only as it ends: Summary's period, Settings' code
// owners, groups and local data, each after the heading is up. A walk begun
// before they draw would leave them out of the controls it counts.
export function readings(page: Page): Locator {
  return page
    .getByRole('main')
    .getByRole('status')
    .filter({ hasText: /^Reading/ })
}

// openSection opens a section from the rail, and waits for it to settle: its
// heading up, and no read of its own still in flight, whether it was answered
// or refused.
export async function openSection(page: Page, name: string): Promise<void> {
  await page
    .getByRole('navigation', { name: 'Sections' })
    .getByRole('button', { name, exact: true })
    .click()
  await expect(page.getByRole('heading', { level: 1, name })).toBeVisible()
  await expect(readings(page)).toHaveCount(0)
}

// openStepSection opens the section a confirm step's opener is in, and the
// Settings tab it is under, if it names one.
export async function openStepSection(
  page: Page,
  { section, tab }: { section: string; tab?: string },
): Promise<void> {
  await openSection(page, section)
  if (tab !== undefined) {
    await openSettingsTab(page, tab)
  }
}

// openSettings opens Settings at the section named.
export async function openSettings(page: Page, section: string): Promise<void> {
  await openSection(page, 'Settings')
  await openSettingsTab(page, section)
}

// openSettingsTab moves Settings, already open, to the section named.
export async function openSettingsTab(page: Page, section: string): Promise<void> {
  await page.getByRole('tab', { name: section, exact: true }).click()
}

// openAnnouncementPreview opens the page, its Slack section and the
// announcement preview, which takes the focus.
export async function openAnnouncementPreview(page: Page): Promise<void> {
  await page.goto('/')
  await openSection(page, 'Slack')
  await page.getByRole('button', { name: 'Announce to Slack' }).click()
  await expect(page.getByRole('group', { name: 'Announcement preview' })).toBeFocused()
}
