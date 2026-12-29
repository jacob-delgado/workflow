import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { Config } from '@/api/generated/types.gen.ts'
import { mockConfig } from '@/dev/mockConfig.ts'
import { fakeApi } from '@/test/fakeApi.ts'
import { renderWithClient } from '@/test/renderWithClient.tsx'
import { inSection } from '@/test/settings.ts'
import { SettingsPanel } from './SettingsPanel.tsx'

// readsAs opens Settings over config, as the configuration a read finds.
function readsAs(config: Config): void {
  fakeApi({ '/api/config': () => Response.json(config, { headers: { ETag: '"read-1"' } }) })
  renderWithClient(<SettingsPanel />)
}

// credential is the password field labeled label in the group named group: a
// password field has no role of its own.
async function credential(group: string, label: string): Promise<HTMLElement> {
  return within(await screen.findByRole('group', { name: group })).getByLabelText(label)
}

// description is the text an element's aria-describedby names: what assistive
// technology reads after its name.
function description(element: HTMLElement): string {
  const ids = (element.getAttribute('aria-describedby') ?? '').split(' ').filter(Boolean)

  return ids.map((id) => document.getElementById(id)?.textContent ?? '').join(' ')
}

const jira = mockConfig.jira

test.each([
  ['the file', { token: '••••••••' }, 'Stored in the file'],
  [
    'the file over the other sources',
    { token: '••••••••', token_env: 'JIRA_TOKEN', token_command: 'pass show jira' },
    'Stored in the file',
  ],
  ['a variable', { token: '', token_env: 'JIRA_TOKEN' }, 'Read from $JIRA_TOKEN'],
  ['a command', { token: '', token_command: 'pass show jira' }, 'Printed by a command you set'],
  [
    'no source of its own',
    { token: '' },
    "Not in the file; your keychain keeps it, where there is one, else jira-cli's, where it keeps one for this Jira",
  ],
])('the Jira token kept in %s says so', async (_where, kept, said) => {
  // Arrange
  readsAs({ ...mockConfig, jira: { ...jira, ...kept } })

  // Act
  const token = await credential('Jira', 'Token')

  // Assert
  expect(description(token)).toContain(said)
})

test.each([
  {
    section: 'Forge and pull requests',
    group: 'Forge',
    label: 'Token',
    kept: { forge: { ...mockConfig.forge, token: '' } },
    said: "Not in the file; your keychain keeps it, where there is one, else the environment or the forge's CLI",
  },
  {
    section: 'Messaging',
    group: 'Messaging',
    label: 'Webhook URL',
    kept: { messaging: { ...mockConfig.messaging, webhook_url: '••••••••' } },
    said: 'Stored in the file',
  },
  {
    section: 'Messaging',
    group: 'Messaging',
    label: 'Refresh token',
    kept: { messaging: { ...mockConfig.messaging, refresh_token: '' } },
    said: 'Not in the file; your keychain keeps it, where there is one',
  },
])(
  'in $section, the $label says where it is kept',
  async ({ section, group, label, kept, said }) => {
    // Arrange
    readsAs({ ...mockConfig, ...kept })
    await inSection(section)

    // Act
    const field = await credential(group, label)

    // Assert
    expect(description(field)).toContain(said)
  },
)

test("the forge token is said to be the keychain's, or else to give way to the environment's and the CLI's", async () => {
  // Arrange
  readsAs(mockConfig)
  await inSection('Forge and pull requests')

  // Act
  const token = await credential('Forge', 'Token')

  // Assert
  expect(description(token)).toContain(
    "One typed is kept in your keychain for the forge's host where there is one; in the file, where there is none, it is read only when neither the environment nor the forge's CLI has one.",
  )
})

test('a token typed over the stored one says it replaces it when saved', async () => {
  // Arrange
  readsAs(mockConfig)
  const token = await credential('Jira', 'Token')

  // Act
  await userEvent.type(token, 'x')

  // Assert
  expect(description(token)).toContain('Replaces the stored token when you save')
})

test('the webhook kept in the keychain is named in Messaging', async () => {
  // Arrange
  readsAs({ ...mockConfig, messaging: { ...mockConfig.messaging, webhook: 'releases' } })
  await inSection('Messaging')

  // Act
  const name = within(
    await screen.findByRole('group', { name: 'Messaging' }),
  ).getByLabelText<HTMLInputElement>('Webhook name')

  // Assert
  expect(name.value).toBe('releases')
  expect(description(name)).toContain('workflow secret set webhook')
})

test("a header's value is said to be kept in the keychain for the address and its name", async () => {
  // Arrange
  readsAs(mockConfig)

  // Act
  const headers = await screen.findByRole('group', { name: 'Headers' })

  // Assert
  expect(headers.textContent).toContain(
    "one typed is kept there for this address and the header's name",
  )
})
