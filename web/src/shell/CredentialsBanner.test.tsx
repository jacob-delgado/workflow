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
        onlookers: [],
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
        onlookers: [],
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

test('names an ignored Confluence token and how to keep it', () => {
  // Arrange
  const keepConfluence = 'Keep it with `workflow secret set confluence`, then remove it from there.'
  useSnapshotStore.setState({
    snapshot: makeSnapshot({
      credentials: {
        store: 'keychain',
        onlookers: [],
        ignored: [
          {
            where: 'home_file',
            file: '~/.workflow.json',
            what: 'confluence.token',
            fix: keepConfluence,
          },
        ],
      },
    }),
  })

  // Act
  render(<CredentialsBanner />)

  // Assert
  expect(screen.getByText('workflow secret set confluence').tagName).toBe('CODE')
  expect(screen.getAllByRole('listitem').map((item) => item.textContent)).toEqual([
    'confluence.token in ~/.workflow.json: Keep it with workflow secret set confluence, then remove it from there.',
  ])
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
        onlookers: [],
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

// proxySeen and proxyFix are what the server says a proxy sees, and what to
// do about it.
const proxySeen =
  '$HTTPS_PROXY, the proxy proxy.example.com:3128, carries each request workflow sends with a ' +
  'credential to a host NO_PROXY does not name, and can read the credential where this machine ' +
  'trusts a certificate the proxy holds.'
const proxyFix =
  "Unset it, or name each service's host in NO_PROXY, with forge.host set to the forge's, unless " +
  'you trust that proxy.'

// aProxy and aReadableToken are a proxy and a Jira token in the home file,
// as the server lists them.
const aProxy = {
  watch: 'proxy',
  where: 'environment',
  what: '$HTTPS_PROXY',
  at: 'proxy.example.com:3128',
  seen: proxySeen,
  fix: proxyFix,
} as const
const aReadableToken = {
  watch: 'readable',
  where: 'home_file',
  file: '~/.workflow.json',
  what: 'jira.token',
  seen: 'jira.token in ~/.workflow.json can be read by every program you run as yourself, an agent among them.',
  fix: 'Keep it with `workflow secret set jira` once a keychain answers here.',
} as const

test('names who else can see a credential, and what to do about each', () => {
  // Arrange
  useSnapshotStore.setState({
    snapshot: makeSnapshot({
      credentials: { store: 'files', ignored: [], onlookers: [aProxy, aReadableToken] },
    }),
  })

  // Act
  render(<CredentialsBanner />)

  // Assert
  const banner = screen.getByRole('status', { name: 'Who else can see a credential' })
  expect(banner.textContent).toContain('workflow doctor lists them too')
  const onlookers = screen.getAllByRole('listitem').map((item) => item.textContent)
  expect(onlookers).toEqual([
    `${proxySeen} ${proxyFix}`,
    `${aReadableToken.seen} Keep it with workflow secret set jira once a keychain answers here.`,
  ])
  expect(screen.getByText('workflow secret set jira').tagName).toBe('CODE')
  expect(screen.queryByRole('status', { name: 'Ignored credentials' })).toBeNull()
})

test('draws the ignored credentials and who else can see one apart', () => {
  // Arrange
  useSnapshotStore.setState({
    snapshot: makeSnapshot({
      credentials: {
        store: 'keychain',
        ignored: [
          { where: 'home_file', file: '~/.workflow.json', what: 'jira.token', fix: keepJira },
        ],
        onlookers: [aProxy],
      },
    }),
  })

  // Act
  render(<CredentialsBanner />)

  // Assert
  const ignored = screen.getByRole('status', { name: 'Ignored credentials' })
  const onlookers = screen.getByRole('status', { name: 'Who else can see a credential' })
  expect(ignored.textContent).toContain('jira.token in ~/.workflow.json')
  expect(ignored.textContent).not.toContain('HTTPS_PROXY')
  expect(onlookers.textContent).toContain(proxySeen)
  expect(onlookers.textContent).not.toContain('jira.token')
})

test('draws no onlooker while there is none', () => {
  // Arrange
  useSnapshotStore.setState({ snapshot: makeSnapshot() })

  // Act
  render(<CredentialsBanner />)

  // Assert
  expect(screen.queryByRole('status', { name: 'Who else can see a credential' })).toBeNull()
})
