import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ChosenFolder } from '@/api/generated/types.gen.ts'
import { useHealthStore } from '@/api/health.ts'
import { mockRepositories } from '@/dev/mockRepositories.ts'
import { listing, openDialog, options } from '@/test/directoryDialog.ts'
import { fakeApi, held } from '@/test/fakeApi.ts'
import { makeHealth } from '@/test/fixtures.ts'
import { renderWithClient } from '@/test/renderWithClient.tsx'
import { RepositoriesPanel } from './RepositoriesPanel.tsx'

// The desktop's own folder dialog, as the directory dialog offers it where the
// server's desktop has one: the folder chosen there becomes where the list
// stands, a dialog closed with none changes nothing, and one that fails says
// why beside the list, which goes on working.

// choosePath is the write that opens the desktop's dialog.
const choosePath = '/api/directories/choose'

// web is the folder the desktop's dialog answers with.
const web: ChosenFolder = { dir: '/home/ana/src/web', shown: '~/src/web' }

// servingWithDialog answers the section's reads and the directory reads, and
// the desktop's dialog with chosen, on a server whose desktop has one.
function servingWithDialog(chosen: unknown): Request[] {
  useHealthStore.setState({ health: makeHealth({ folder_dialog: true }) })

  return fakeApi({
    '/api/repositories': mockRepositories(),
    '/api/directories': listing,
    [choosePath]: chosen,
  })
}

// chooseFolder is the button that opens the desktop's dialog.
function chooseFolder(): HTMLElement {
  return within(screen.getByRole('dialog', { name: 'Go to a directory' })).getByRole('button', {
    name: 'Choose folder…',
  })
}

test('with no folder dialog on the server’s desktop, the list alone is offered', async () => {
  // Arrange
  useHealthStore.setState({ health: makeHealth({ folder_dialog: false }) })
  fakeApi({ '/api/repositories': mockRepositories(), '/api/directories': listing })
  const user = userEvent.setup()
  renderWithClient(<RepositoriesPanel />)

  // Act
  await openDialog(user)

  // Assert
  await waitFor(() => {
    expect(options().length).toBeGreaterThan(0)
  })
  expect(screen.queryByRole('button', { name: 'Choose folder…' })).toBeNull()
})

test('the folder chosen in the desktop’s dialog becomes where the list stands, its switch first', async () => {
  // Arrange
  const requests = servingWithDialog(web)
  const user = userEvent.setup()
  renderWithClient(<RepositoriesPanel />)
  const field = await openDialog(user)

  // Act
  await user.click(chooseFolder())

  // Assert
  await waitFor(() => {
    expect(field).toHaveProperty('value', '~/src/web/')
  })
  expect(document.activeElement).toBe(field)
  await waitFor(() => {
    expect(options()[0]).toBe('switch here~/src/web')
  })
  expect(screen.getByRole('button', { name: 'Switch to ~/src/web' })).toBeTruthy()
  expect(
    requests.filter((request) => request.url.endsWith(choosePath)).map((r) => r.method),
  ).toEqual(['POST'])
})

test('a desktop dialog closed with nothing chosen leaves the list as it stood', async () => {
  // Arrange
  servingWithDialog(() => new Response(null, { status: 204 }))
  const user = userEvent.setup()
  renderWithClient(<RepositoriesPanel />)
  const field = await openDialog(user)
  await user.type(field, '~/src/')

  // Act
  await user.click(chooseFolder())

  // Assert
  await waitFor(() => {
    expect(chooseFolder().getAttribute('aria-disabled')).toBeNull()
  })
  expect(field).toHaveProperty('value', '~/src/')
  expect(screen.queryByRole('alert')).toBeNull()
})

test('a desktop dialog that fails says why, and the list goes on', async () => {
  // Arrange
  servingWithDialog(() =>
    Response.json(
      {
        type: 'about:blank',
        title: 'Internal Server Error',
        status: 500,
        code: 'internal',
        detail: 'the server could not answer; try again',
      },
      { status: 500, headers: { 'Content-Type': 'application/problem+json' } },
    ),
  )
  const user = userEvent.setup()
  renderWithClient(<RepositoriesPanel />)
  await openDialog(user)

  // Act
  await user.click(chooseFolder())

  // Assert
  expect((await screen.findByRole('alert')).textContent).toBe(
    'the server could not answer; try again',
  )
  expect(options().length).toBeGreaterThan(0)
})

test('while the desktop’s dialog is open its button is held, keeping the focus', async () => {
  // Arrange
  const answer = held<ChosenFolder>()
  servingWithDialog(() => answer.promise)
  const user = userEvent.setup()
  renderWithClient(<RepositoriesPanel />)
  await openDialog(user)

  // Act
  await user.click(chooseFolder())

  // Assert
  expect(chooseFolder().getAttribute('aria-disabled')).toBe('true')
  expect(document.activeElement).toBe(chooseFolder())
})

test('closing the directory dialog while the desktop’s is open ends its request, closing it', async () => {
  // Arrange
  const answer = held<ChosenFolder>()
  const requests = servingWithDialog(() => answer.promise)
  const user = userEvent.setup()
  renderWithClient(<RepositoriesPanel />)
  await openDialog(user)
  await user.click(chooseFolder())

  // Act
  await user.click(screen.getByRole('button', { name: 'Cancel' }))

  // Assert
  const asked = requests.find((request) => request.url.endsWith(choosePath))
  expect(asked?.signal.aborted).toBe(true)
})
