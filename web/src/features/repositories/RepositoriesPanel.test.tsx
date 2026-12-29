import { act, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { DirectoryListing, Repositories } from '@/api/generated/types.gen.ts'
import { useSnapshotStore } from '@/api/snapshot.ts'
import { mockDirectories, mockRepositories } from '@/dev/mockRepositories.ts'
import { makeSnapshot } from '@/test/fixtures.ts'
import { fakeApi, keptBeside, refusedThenHeld, tryAgainShown } from '@/test/fakeApi.ts'
import { appQueryClient, renderWithClient } from '@/test/renderWithClient.tsx'
import { RepositoriesPanel } from './RepositoriesPanel.tsx'

// serving answers the section's reads as the mockup does, keeps each write
// asked, and answers a switch with web as where the server works.
function serving(repositories: Repositories = mockRepositories()): Request[] {
  return fakeApi({
    '/api/repositories': repositories,
    '/api/repositories/favorites': repositories,
    '/api/repositories/here': {
      ...repositories,
      here: {
        ...repositories.here,
        dir: '/home/ana/src/web',
        shown: '~/src/web',
        root_shown: '~/src/web',
      },
    },
    '/api/directories': (url: URL): DirectoryListing =>
      mockDirectories(url.searchParams.get('path') ?? '/home/ana/src/api/cmd'),
  })
}

test('where the server works reads as the repository, then the path within it', async () => {
  // Arrange
  serving()

  // Act
  renderWithClient(<RepositoriesPanel />)

  // Assert
  const workingIn = await screen.findByRole('region', { name: 'Working in' })
  expect(within(workingIn).getByText('/cmd').parentElement?.textContent).toBe('~/src/api/cmd')
  expect(within(workingIn).getByText('Origin').nextElementSibling?.textContent).toBe(
    'github.com/acme/api',
  )
})

test('the configuration is the home file and the section that applies here', async () => {
  // Arrange
  serving()

  // Act
  renderWithClient(<RepositoriesPanel />)

  // Assert
  const workingIn = await screen.findByRole('region', { name: 'Working in' })
  expect(within(workingIn).getByText('~/.workflow.json').parentElement?.textContent).toBe(
    '~/.workflow.json, section github.com/acme/api',
  )
})

test('a directory in no repository says so', async () => {
  // Arrange
  const plain = mockRepositories()
  plain.here = {
    ...plain.here,
    root: '',
    root_shown: '',
    within: '',
    origin: '',
    config: '',
    repository_key: '',
  }
  serving(plain)

  // Act
  renderWithClient(<RepositoriesPanel />)

  // Assert
  expect(await screen.findByText('None: this directory is in no repository')).toBeTruthy()
  expect(screen.getByText('None, so the defaults apply')).toBeTruthy()
})

test('each favorite says what is there now, and one not there cannot be switched to', async () => {
  // Arrange
  serving()

  // Act
  renderWithClient(<RepositoriesPanel />)

  // Assert
  const favorites = await screen.findByRole('list', { name: 'Favorites' })
  expect(within(favorites).getByText('Not there any more')).toBeTruthy()
  expect(within(favorites).getByRole('button', { name: 'Switch to ~/src/web' })).toBeTruthy()
  expect(within(favorites).queryByRole('button', { name: 'Switch to ~/old-site' })).toBeNull()
})

test('each worktree says what it has checked out, and only another one there can be switched to', async () => {
  // Arrange
  serving()

  // Act
  renderWithClient(<RepositoriesPanel />)

  // Assert
  const worktrees = await screen.findByRole('list', { name: 'Worktrees' })
  const said = within(worktrees)
    .getAllByRole('listitem')
    .map((row) => row.textContent)
  expect(said).toEqual([
    '~/src/apiWhere you work, on main',
    '~/src/api-feat-PROJ-7-rate-limitsOn feat/PROJ-7-rate-limits, lockedSwitch',
    '~/src/api-reviewAt 5e0b7aa, detachedSwitch',
    '~/src/api-spikeNot there any more',
  ])
  expect(within(worktrees).getByRole('button', { name: 'Switch to ~/src/api-review' })).toBeTruthy()
  expect(within(worktrees).queryByRole('button', { name: 'Switch to ~/src/api' })).toBeNull()
  expect(within(worktrees).queryByRole('button', { name: 'Switch to ~/src/api-spike' })).toBeNull()
})

test('switching to a worktree asks first, then switches', async () => {
  // Arrange
  const asked = serving()
  const user = userEvent.setup()
  renderWithClient(<RepositoriesPanel />)
  const worktrees = await screen.findByRole('list', { name: 'Worktrees' })
  await user.click(within(worktrees).getByRole('button', { name: 'Switch to ~/src/api-review' }))

  // Act
  await user.click(screen.getByRole('button', { name: 'Switch' }))

  // Assert
  expect(await screen.findByText('Switched to ~/src/web.')).toBeTruthy()
  const switched = asked.find((request) => request.url.endsWith('/api/repositories/here'))
  expect(await switched?.json()).toEqual({ dir: '/home/ana/src/api-review' })
})

test('worktrees that cannot be read say why, and the favorites still list', async () => {
  // Arrange
  const unread = mockRepositories()
  unread.worktrees = []
  unread.worktrees_error = 'the server is not running in a git repository'
  serving(unread)

  // Act
  renderWithClient(<RepositoriesPanel />)

  // Assert
  expect(
    await screen.findByText(
      'The worktrees could not be read: the server is not running in a git repository',
    ),
  ).toBeTruthy()
  expect(screen.getByRole('list', { name: 'Favorites' })).toBeTruthy()
})

test('with no worktrees to list there is no Worktrees heading', async () => {
  // Arrange
  const none = mockRepositories()
  none.worktrees = []
  serving(none)

  // Act
  renderWithClient(<RepositoriesPanel />)

  // Assert
  await screen.findByRole('list', { name: 'Favorites' })
  expect(screen.queryByRole('heading', { name: 'Worktrees' })).toBeNull()
})

test('adding where you work to the favorites says so', async () => {
  // Arrange
  const asked = serving()
  const user = userEvent.setup()
  renderWithClient(<RepositoriesPanel />)

  // Act
  await user.click(await screen.findByRole('button', { name: 'Add to favorites' }))

  // Assert
  expect(await screen.findByText('Added ~/src/api/cmd to favorites.')).toBeTruthy()
  const write = asked.find((request) => request.method === 'PUT')
  expect(await write?.json()).toEqual({ dir: '/home/ana/src/api/cmd' })
})

test('a switch is asked once more, then made', async () => {
  // Arrange
  const asked = serving()
  const user = userEvent.setup()
  renderWithClient(<RepositoriesPanel />)
  await user.click(await screen.findByRole('button', { name: 'Switch to ~/src/web' }))

  // Act
  const question = await screen.findByRole('group', { name: 'Switch to ~/src/web?' })
  await user.click(within(question).getByRole('button', { name: 'Switch' }))

  // Assert
  expect(await screen.findByText('Switched to ~/src/web.')).toBeTruthy()
  const write = asked.find((request) => new URL(request.url).pathname === '/api/repositories/here')
  expect(await write?.json()).toEqual({ dir: '/home/ana/src/web' })
})

test('a switch backed out of is not made', async () => {
  // Arrange
  const asked = serving()
  const user = userEvent.setup()
  renderWithClient(<RepositoriesPanel />)
  await user.click(await screen.findByRole('button', { name: 'Switch to ~/src/web' }))

  // Act
  await user.click(await screen.findByRole('button', { name: 'Back' }))

  // Assert
  expect(screen.queryByRole('group', { name: 'Switch to ~/src/web?' })).toBeNull()
  expect(asked.some((request) => request.method === 'PUT')).toBe(false)
})

test('removing where you work forgets the favorite by the name it was kept under', async () => {
  // Arrange
  // A favorite kept through a link to where the server works is that
  // directory under another name; that name is the one to forget.
  const linked = mockRepositories()
  linked.favorites = [
    { dir: '/home/ana/linked/cmd', shown: '~/linked/cmd', state: 'here', origin: '' },
  ]
  const asked = serving(linked)
  const user = userEvent.setup()
  renderWithClient(<RepositoriesPanel />)

  // Act
  await user.click(await screen.findByRole('button', { name: 'Remove from favorites' }))

  // Assert
  await screen.findByText('Removed ~/linked/cmd from favorites.')
  const write = asked.find((request) => request.method === 'DELETE')
  expect(new URL(write?.url ?? '').searchParams.get('dir')).toBe('/home/ana/linked/cmd')
})

test('a switch made here tells the page where it works at once', async () => {
  // Arrange
  // Until it does, the page's writes name the directory left, and the server
  // refuses them.
  serving()
  useSnapshotStore.setState({ snapshot: makeSnapshot({ here: '/home/ana/src/api/cmd' }) })
  const user = userEvent.setup()
  renderWithClient(<RepositoriesPanel />)
  await user.click(await screen.findByRole('button', { name: 'Switch to ~/src/web' }))

  // Act
  await user.click(
    within(await screen.findByRole('group', { name: 'Switch to ~/src/web?' })).getByRole('button', {
      name: 'Switch',
    }),
  )

  // Assert
  await screen.findByText('Switched to ~/src/web.')
  expect(useSnapshotStore.getState().snapshot?.here).toBe('/home/ana/src/web')
})

test.each(['stale', 'closed'] as const)(
  'a switch made over a stream gone %s keeps nothing of the directory left',
  async (status) => {
    // Arrange
    // No frame the page can read will come to show where it works now, so
    // the snapshot of the directory left must not stand for it.
    serving()
    useSnapshotStore.setState({ status, snapshot: makeSnapshot({ here: '/home/ana/src/api/cmd' }) })
    const user = userEvent.setup()
    renderWithClient(<RepositoriesPanel />)
    await user.click(await screen.findByRole('button', { name: 'Switch to ~/src/web' }))

    // Act
    await user.click(
      within(await screen.findByRole('group', { name: 'Switch to ~/src/web?' })).getByRole(
        'button',
        { name: 'Switch' },
      ),
    )

    // Assert
    await screen.findByText('Switched to ~/src/web.')
    expect(useSnapshotStore.getState().snapshot).toBeNull()
  },
)

test('a write after a switch over a stream gone stale names the directory switched to', async () => {
  // Arrange
  // The server refuses a write naming another directory than it works in;
  // one naming none it takes wherever it works, which a switch made
  // elsewhere since, which this stream cannot show, may have moved.
  const asked = serving()
  useSnapshotStore.setState({
    status: 'stale',
    snapshot: makeSnapshot({ here: '/home/ana/src/api/cmd' }),
  })
  const user = userEvent.setup()
  renderWithClient(<RepositoriesPanel />)
  await user.click(await screen.findByRole('button', { name: 'Switch to ~/src/web' }))
  await user.click(
    within(await screen.findByRole('group', { name: 'Switch to ~/src/web?' })).getByRole('button', {
      name: 'Switch',
    }),
  )
  await screen.findByText('Switched to ~/src/web.')

  // Act
  await user.click(await screen.findByRole('button', { name: 'Add to favorites' }))

  // Assert
  await screen.findByText(/to favorites\.$/)
  const write = asked.find((request) => request.url.endsWith('/api/repositories/favorites'))
  expect(write?.headers.get('Workflow-Here')).toBe(encodeURIComponent('/home/ana/src/web'))
})

test('where the server works that cannot be read says why, and reads again on Try again', async () => {
  // Arrange
  let answers = 0
  fakeApi({
    '/api/repositories': () => {
      answers++

      return answers === 1
        ? Response.json(
            {
              type: 'about:blank',
              title: 'Forbidden',
              status: 403,
              code: 'forbidden',
              detail: 'the request was refused',
            },
            { status: 403 },
          )
        : mockRepositories()
    },
    '/api/directories': mockDirectories('/home/ana/src/api/cmd'),
  })
  const user = userEvent.setup()
  renderWithClient(<RepositoriesPanel />)

  // Act
  await user.click(await screen.findByRole('button', { name: 'Try again' }))

  // Assert
  expect(await screen.findByRole('region', { name: 'Working in' })).toBeTruthy()
})

test('Try again beside where the server works keeps its place and focus while it reads', async () => {
  // Arrange
  const user = userEvent.setup()
  fakeApi({ '/api/repositories': refusedThenHeld('the request was refused') })
  renderWithClient(<RepositoriesPanel />)
  const retry = await screen.findByRole('button', { name: 'Try again' })

  // Act
  await user.click(retry)

  // Assert
  expect(await tryAgainShown(retry)).toEqual(keptBeside('the request was refused'))
})

test('a read again after a refusal answered says it reads, not the refusal it got past', async () => {
  // Arrange
  const user = userEvent.setup()
  let reads = 0
  fakeApi({
    '/api/repositories': () => {
      reads++
      if (reads === 1) {
        return refusedThenHeld('the request was refused')()
      }

      return reads === 2 ? mockRepositories() : new Promise<Response>(() => undefined)
    },
    '/api/directories': mockDirectories('/home/ana/src/api/cmd'),
  })
  const client = appQueryClient()
  renderWithClient(<RepositoriesPanel />, client)
  await user.click(await screen.findByRole('button', { name: 'Try again' }))
  await screen.findByRole('region', { name: 'Working in' })

  // Act
  act(() => {
    void client.resetQueries()
  })

  // Assert
  expect(await screen.findByText('Reading where the server works…')).toBeTruthy()
  expect(screen.queryByRole('alert')).toBeNull()
})

test('favorites the server cannot keep offer no change', async () => {
  // Arrange
  const unkept = mockRepositories()
  unkept.favorites_kept = false
  serving(unkept)

  // Act
  renderWithClient(<RepositoriesPanel />)

  // Assert
  expect(await screen.findByText(/Favorites are not kept here/)).toBeTruthy()
  expect(screen.queryByRole('button', { name: /Remove .* from favorites/ })).toBeNull()
  expect(screen.queryByRole('button', { name: 'Add to favorites' })).toBeNull()
})

test('no favorites yet invites adding one', async () => {
  // Arrange
  const none = mockRepositories()
  none.favorites = []
  serving(none)

  // Act
  renderWithClient(<RepositoriesPanel />)

  // Assert
  expect(await screen.findByText(/No favorites yet/)).toBeTruthy()
})
