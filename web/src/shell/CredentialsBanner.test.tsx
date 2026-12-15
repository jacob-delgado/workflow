import { render, screen } from '@testing-library/react'
import { useSnapshotStore } from '@/api/snapshot.ts'
import { makeSnapshot } from '@/test/fixtures.ts'
import { CredentialsBanner } from './CredentialsBanner.tsx'

// keepJira and keepForge are what the server says to do about a source of
// the Jira token and of the forge's.
const keepJira = 'Keep it with `workflow secret set jira`, then remove it from there.'
const keepForge = 'Keep it with `workflow secret set forge`, then unset it.'

test('names each ignored source and where it is', () => {
  // Arrange
  useSnapshotStore.setState({
    snapshot: makeSnapshot({
      credentials: {
        store: 'keychain',
        ignored: [
          { where: 'home_file', file: '~/.workflow.json', what: 'jira.token', fix: keepJira },
          {
            where: 'repository_file',
            file: '~/src/api/.workflow.json',
            what: 'jira.token_env',
            fix: keepJira,
          },
          { where: 'environment', what: '$GITHUB_TOKEN', fix: keepForge },
        ],
      },
    }),
  })

  // Act
  render(<CredentialsBanner />)

  // Assert
  const banner = screen.getByRole('status', { name: 'Ignored credentials' })
  expect(banner.textContent).toContain('the macOS keychain alone')
  const sources = screen.getAllByRole('listitem').map((item) => item.textContent)
  expect(sources).toEqual([
    'jira.token in ~/.workflow.json: Keep it with workflow secret set jira, then remove it from there.',
    'jira.token_env in ~/src/api/.workflow.json: Keep it with workflow secret set jira, then remove it from there.',
    '$GITHUB_TOKEN in the environment: Keep it with workflow secret set forge, then unset it.',
  ])
})

test('says what to do about each source, its command as code', () => {
  // Arrange
  useSnapshotStore.setState({
    snapshot: makeSnapshot({
      credentials: {
        store: 'secret_service',
        ignored: [
          { where: 'home_file', file: '~/.workflow.json', what: 'jira.token', fix: keepJira },
          {
            where: 'environment',
            what: '$WORKFLOW_SLACK_API',
            fix: 'Point it at this machine, or unset it.',
          },
        ],
      },
    }),
  })

  // Act
  render(<CredentialsBanner />)

  // Assert
  const banner = screen.getByRole('status', { name: 'Ignored credentials' })
  expect(banner.textContent).toContain('the Secret Service alone')
  expect(screen.getByText('workflow secret set jira').tagName).toBe('CODE')
  const [token, address] = screen.getAllByRole('listitem').map((item) => item.textContent)
  expect(token).toContain('Keep it with workflow secret set jira')
  expect(address).toContain('Point it at this machine, or unset it.')
  expect(address).not.toContain('workflow secret set')
})

test('is absent when nothing is ignored', () => {
  // Arrange
  useSnapshotStore.setState({ snapshot: makeSnapshot() })

  // Act
  render(<CredentialsBanner />)

  // Assert
  expect(screen.queryByRole('status', { name: 'Ignored credentials' })).toBeNull()
})

test('is absent before the first update', () => {
  // Arrange
  useSnapshotStore.setState({ snapshot: null })

  // Act
  render(<CredentialsBanner />)

  // Assert
  expect(screen.queryByRole('status', { name: 'Ignored credentials' })).toBeNull()
})

test('names no keychain in particular where the server looked for none', () => {
  // Arrange
  useSnapshotStore.setState({
    snapshot: makeSnapshot({
      credentials: {
        ignored: [
          { where: 'home_file', file: '~/.workflow.json', what: 'jira.token', fix: keepJira },
        ],
      },
    }),
  })

  // Act
  render(<CredentialsBanner />)

  // Assert
  const banner = screen.getByRole('status', { name: 'Ignored credentials' })
  expect(banner.textContent).toContain('from the keychain alone')
})
