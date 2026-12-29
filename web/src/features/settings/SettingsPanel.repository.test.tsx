import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { Config } from '@/api/generated/types.gen.ts'
import { mockConfig } from '@/dev/mockConfig.ts'
import { mockRepositories } from '@/dev/mockRepositories.ts'
import { fakeApi } from '@/test/fakeApi.ts'
import { renderWithClient } from '@/test/renderWithClient.tsx'
import { inSection } from '@/test/settings.ts'
import { SettingsPanel } from './SettingsPanel.tsx'

// The home file's section for the repository the server works in, as a user
// meets it in Settings' This repository: each row empty takes the setting
// everywhere, shown as its placeholder; what is typed is saved in that
// section alone, and every other section rides back as read.

// apiKey is the section the mock repositories work in.
const apiKey = 'github.com/acme/api'

// opened opens Settings over config, working where key's section applies,
// and returns the configurations each save sent.
async function opened(config: Config, key = apiKey): Promise<Config[]> {
  const saved: Config[] = []
  const repositories = mockRepositories()
  fakeApi({
    '/api/config': async (_at: URL, asked: Request) => {
      if (asked.method === 'PUT') {
        saved.push((await asked.clone().json()) as Config)
      }

      return Response.json(saved.at(-1) ?? config, { headers: { ETag: '"read-1"' } })
    },
    '/api/repositories': { ...repositories, here: { ...repositories.here, repository_key: key } },
  })
  renderWithClient(<SettingsPanel />)
  await inSection('This repository')

  return saved
}

// saved saves the form, and waits for the save to be said.
async function saved(): Promise<void> {
  await userEvent.click(screen.getByRole('button', { name: /save changes/i }))
  await screen.findByText(/saved/i)
}

test("shows the setting everywhere as an empty row's placeholder", async () => {
  // Act
  await opened(mockConfig)

  // Assert
  const project = await screen.findByLabelText<HTMLInputElement>('Jira project here')
  expect(project.value).toBe('')
  expect(project.placeholder).toBe('PROJ, from everywhere')
})

test('a value typed is saved in the section for this repository alone', async () => {
  // Arrange
  const sent = await opened(mockConfig)
  await userEvent.type(await screen.findByLabelText('Jira project here'), 'API')

  // Act
  await saved()

  // Assert
  const last = sent.at(-1)
  expect(last?.repositories?.[apiKey]?.jira?.project).toBe('API')
  expect(last?.jira.project).toBe('PROJ')
})

test('clearing every row drops the section, and keeps the others', async () => {
  // Arrange
  const sections = {
    [apiKey]: { jira: { project: 'API' } },
    'github.com/acme/web': { messaging: { channel: '#web' } },
  }
  const sent = await opened({ ...mockConfig, repositories: sections })
  await userEvent.clear(await screen.findByLabelText('Jira project here'))

  // Act
  await saved()

  // Assert
  expect(sent.at(-1)?.repositories).toEqual({
    'github.com/acme/web': { messaging: { channel: '#web' } },
  })
})

test('off here is saved as false over a setting on everywhere', async () => {
  // Arrange
  const sent = await opened(mockConfig)
  await userEvent.selectOptions(
    await screen.findByLabelText('Announce once CI passes, in this repository'),
    'Off',
  )

  // Act
  await saved()

  // Assert
  expect(sent.at(-1)?.repositories?.[apiKey]?.messaging?.auto_announce).toBe(false)
})

test('outside a repository it says no section applies', async () => {
  // Act
  await opened(mockConfig, '')

  // Assert
  expect(await screen.findByText(/No section applies here/)).toBeTruthy()
  expect(screen.queryByLabelText('Jira project here')).toBeNull()
})

// spelledKey is api's section as a home file may spell it: a key matches a
// section's whatever the case of either.
const spelledKey = 'github.com/Acme/API'

test('shows a section the file spells in another case', async () => {
  // Act
  await opened({ ...mockConfig, repositories: { [spelledKey]: { jira: { project: 'API' } } } })

  // Assert
  const project = await screen.findByLabelText<HTMLInputElement>('Jira project here')
  expect(project.value).toBe('API')
})

test('a section spelled in another case is saved under its spelling alone', async () => {
  // Arrange
  const sent = await opened({
    ...mockConfig,
    repositories: { [spelledKey]: { jira: { project: 'API' } } },
  })
  const project = await screen.findByLabelText('Jira project here')
  await userEvent.clear(project)
  await userEvent.type(project, 'NEW')

  // Act
  await saved()

  // Assert
  expect(sent.at(-1)?.repositories).toEqual({ [spelledKey]: { jira: { project: 'NEW' } } })
})
