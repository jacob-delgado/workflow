import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { Config } from '@/api/generated/types.gen.ts'
import { mockConfig } from '@/dev/mockConfig.ts'
import { fakeApi } from '@/test/fakeApi.ts'
import { renderWithClient } from '@/test/renderWithClient.tsx'
import { inSection } from '@/test/settings.ts'
import { SettingsPanel } from './SettingsPanel.tsx'

// opened opens Settings' Confluence section over config, answering a save
// with what it was sent, and returns the requests the page made.
async function opened(config: Config = mockConfig): Promise<Request[]> {
  const requests = fakeApi({
    '/api/config': async (_at: URL, asked: Request) => {
      const answer: unknown = asked.method === 'PUT' ? await asked.clone().json() : config

      return Response.json(answer, { headers: { ETag: '"read-1"' } })
    },
  })
  renderWithClient(<SettingsPanel />)
  await inSection('Confluence')

  return requests
}

// sent is the body of the one save the page made.
async function sent(requests: Request[]): Promise<Config> {
  const [put, ...more] = requests.filter((request) => request.method === 'PUT')
  if (put === undefined || more.length > 0) {
    throw new Error(`${String(more.length + (put ? 1 : 0))} saves were sent, not one`)
  }

  return (await put.json()) as Config
}

// confluence is the field labeled label in Confluence's fieldset.
async function confluence(label: string): Promise<HTMLElement> {
  return within(await screen.findByRole('group', { name: 'Confluence' })).getByLabelText(label)
}

// description is the text an element's aria-describedby names.
function description(element: HTMLElement): string {
  const ids = (element.getAttribute('aria-describedby') ?? '').split(' ').filter(Boolean)

  return ids.map((id) => document.getElementById(id)?.textContent ?? '').join(' ')
}

test("Confluence's section holds its address as the file has it", async () => {
  // Arrange
  await opened()

  // Act
  const address = await confluence('Base URL')

  // Assert
  expect(address).toHaveProperty('value', 'https://wiki.example.com')
})

test('a stored Confluence token is said to be in the file', async () => {
  // Arrange
  await opened()

  // Act
  const token = await confluence('Token')

  // Assert
  expect(description(token)).toContain('Stored in the file')
})

test('a stored Confluence token left empty is sent back as read, so the save keeps it', async () => {
  // Arrange
  const requests = await opened()
  const address = await confluence('Base URL')
  await userEvent.clear(address)
  await userEvent.type(address, 'https://wiki.example.org')

  // Act
  await userEvent.click(screen.getByRole('button', { name: /save changes/i }))

  // Assert
  await screen.findByText(/saved/i)
  const body = await sent(requests)
  expect(body.confluence).toEqual({
    ...mockConfig.confluence,
    base_url: 'https://wiki.example.org',
  })
})

test('a Confluence token read from a variable names it', async () => {
  // Arrange
  await opened({
    ...mockConfig,
    confluence: { ...mockConfig.confluence, token: '', token_env: 'CONFLUENCE_TOKEN' },
  })

  // Act
  const token = await confluence('Token')

  // Assert
  expect(description(token)).toContain('Read from $CONFLUENCE_TOKEN')
})

test('a Confluence token with no source of its own is said to be the keychain’s', async () => {
  // Arrange
  await opened({ ...mockConfig, confluence: { ...mockConfig.confluence, token: '' } })

  // Act
  const token = await confluence('Token')

  // Assert
  expect(description(token)).toContain(
    'Not in the file; your keychain keeps it, where there is one',
  )
})

test('removing the Confluence token asks first, then saves it as null', async () => {
  // Arrange
  const requests = await opened()

  // Act
  await userEvent.click(screen.getByRole('button', { name: 'Remove the Confluence token…' }))
  const question = screen.getByRole('group', { name: 'Remove the Confluence token from the file?' })
  await userEvent.click(within(question).getByRole('button', { name: 'Remove' }))

  // Assert
  await screen.findByText('Removed the Confluence token.')
  const body = await sent(requests)
  expect(body.confluence.token).toBeNull()
  expect(body.jira.token).toBe(mockConfig.jira.token)
})
