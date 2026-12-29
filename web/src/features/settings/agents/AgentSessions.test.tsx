import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { AgentSession } from '@/api/generated/types.gen.ts'
import { useHealthStore } from '@/api/health.ts'
import { fakeApi } from '@/test/fakeApi.ts'
import { makeHealth } from '@/test/fixtures.ts'
import { renderWithClient } from '@/test/renderWithClient.tsx'
import { AgentSessions } from './AgentSessions.tsx'

const claude = {
  id: 'ABCDEFGHJK',
  name: 'claude',
  tier: 'notify',
  projects: ['PROJ'],
  forge_issues: false,
  expires: '2026-12-28T18:00:00Z',
} satisfies AgentSession

const file = '/run/user/1000/workflow/agent-ABCDEFGHJK.json'

// handingOver answers the list with what has been handed over and not
// revoked, hands one over as asked, and revokes one, recording each request.
function handingOver(live: AgentSession[]): Request[] {
  let sessions = live

  return fakeApi({
    '/api/agent-sessions': async (_: URL, asked: Request) => {
      if (asked.method === 'POST') {
        const grant = (await asked.clone().json()) as { name: string; tier: AgentSession['tier'] }
        const session = { ...claude, name: grant.name, tier: grant.tier }
        sessions = [...sessions, session]

        return Response.json({ session, file }, { status: 201 })
      }

      return { sessions }
    },
    [`/api/agent-sessions/${claude.id}`]: () => {
      sessions = sessions.filter((each) => each.id !== claude.id)

      return new Response(null, { status: 204 })
    },
  })
}

test('lists each live agent session with its tier and when it ends', async () => {
  // Arrange
  handingOver([claude])

  // Act
  renderWithClient(<AgentSessions />)

  // Assert
  const table = await screen.findByRole('table', { name: 'Live agent sessions' })
  const [, row] = within(table).getAllByRole('row')
  expect(row?.textContent).toContain('claude')
  expect(row?.textContent).toContain('Notify')
  expect(row?.textContent).toContain('Writes to issues of PROJ')
  expect(within(table).getByRole('button', { name: 'Revoke claude…' })).toBeTruthy()
})

test('says a session writes to forge issues when it was given them', async () => {
  // Arrange
  handingOver([{ ...claude, projects: [], forge_issues: true }])

  // Act
  renderWithClient(<AgentSessions />)

  // Assert
  const table = await screen.findByRole('table', { name: 'Live agent sessions' })
  const [, row] = within(table).getAllByRole('row')
  expect(row?.textContent).toContain('Writes to forge issues')
})

test('says no agent session is live when none is', async () => {
  // Arrange
  handingOver([])

  // Act
  renderWithClient(<AgentSessions />)

  // Assert
  expect(await screen.findByText(/No agent session is live/)).toBeTruthy()
})

test('hands an agent session over and says which file holds it', async () => {
  // Arrange
  const requests = handingOver([])
  const user = userEvent.setup()
  renderWithClient(<AgentSessions />)
  await user.type(await screen.findByRole('textbox', { name: 'Name' }), 'claude')
  await user.selectOptions(screen.getByRole('combobox', { name: 'Tier' }), 'local')

  // Act
  await user.click(screen.getByRole('button', { name: 'Hand over' }))

  // Assert
  expect(await screen.findByText(file, { exact: false })).toBeTruthy()
  const posted = requests.find((request) => request.method === 'POST')
  expect(await posted?.json()).toEqual({
    name: 'claude',
    tier: 'local',
    hours: 8,
    forge_issues: false,
  })
  expect(await screen.findByRole('row', { name: /claude/ })).toBeTruthy()
})

test('hands an agent session over with the projects and forge issues it may write to', async () => {
  // Arrange
  const requests = handingOver([])
  const user = userEvent.setup()
  renderWithClient(<AgentSessions />)
  await user.type(await screen.findByRole('textbox', { name: 'Name' }), 'claude')
  await user.type(screen.getByRole('textbox', { name: 'Projects' }), 'abc, ZED')
  await user.click(screen.getByRole('checkbox', { name: 'Forge issues too' }))

  // Act
  await user.click(screen.getByRole('button', { name: 'Hand over' }))

  // Assert
  await screen.findByText(file, { exact: false })
  const posted = requests.find((request) => request.method === 'POST')
  expect(await posted?.json()).toEqual({
    name: 'claude',
    tier: 'notify',
    hours: 8,
    projects: ['ABC', 'ZED'],
    forge_issues: true,
  })
})

test('refuses a project that is no key', async () => {
  // Arrange
  const requests = handingOver([])
  const user = userEvent.setup()
  renderWithClient(<AgentSessions />)
  await user.type(await screen.findByRole('textbox', { name: 'Name' }), 'claude')
  await user.type(screen.getByRole('textbox', { name: 'Projects' }), 'ABC-1')

  // Act
  await user.click(screen.getByRole('button', { name: 'Hand over' }))

  // Assert
  expect(await screen.findByText(/ABC-1 is no project's key/)).toBeTruthy()
  expect(requests.some((request) => request.method === 'POST')).toBe(false)
})

test('revokes an agent session once asked to', async () => {
  // Arrange
  const requests = handingOver([claude])
  const user = userEvent.setup()
  renderWithClient(<AgentSessions />)
  await user.click(await screen.findByRole('button', { name: 'Revoke claude…' }))

  // Act
  await user.click(screen.getByRole('button', { name: 'Revoke' }))

  // Assert
  expect(await screen.findByText(/No agent session is live/)).toBeTruthy()
  expect(requests.some((request) => request.method === 'DELETE')).toBe(true)
  expect(await screen.findByText('Revoked claude.')).toBeTruthy()
})

test('revokes nothing when the question is canceled', async () => {
  // Arrange
  const requests = handingOver([claude])
  const user = userEvent.setup()
  renderWithClient(<AgentSessions />)
  await user.click(await screen.findByRole('button', { name: 'Revoke claude…' }))

  // Act
  await user.click(screen.getByRole('button', { name: 'Cancel' }))

  // Assert
  expect(requests.some((request) => request.method === 'DELETE')).toBe(false)
  expect(document.activeElement).toBe(screen.getByRole('button', { name: 'Revoke claude…' }))
})

test('asks before revoking below the list, not inside its row', async () => {
  // Arrange
  handingOver([claude])
  const user = userEvent.setup()
  renderWithClient(<AgentSessions />)
  const table = await screen.findByRole('table', { name: 'Live agent sessions' })

  // Act
  await user.click(within(table).getByRole('button', { name: 'Revoke claude…' }))

  // Assert
  expect(screen.getByRole('group', { name: 'Revoke claude?' })).toBeTruthy()
  expect(within(table).queryByRole('group', { name: 'Revoke claude?' })).toBeNull()
})

test('holds handing over back under --dry-run', async () => {
  // Arrange
  handingOver([])
  useHealthStore.setState({ health: makeHealth({ dry_run: true }) })

  // Act
  renderWithClient(<AgentSessions />)

  // Assert
  expect(await screen.findByText(/Handing over is held back/)).toBeTruthy()
  expect(screen.queryByRole('button', { name: 'Hand over' })).toBeNull()
})

test('says why a hand-over was refused', async () => {
  // Arrange
  fakeApi({
    '/api/agent-sessions': (_: URL, asked: Request) =>
      asked.method === 'POST'
        ? Response.json(
            {
              status: 422,
              code: 'unprocessable',
              title: '',
              type: '',
              detail: 'nowhere to hand over',
            },
            { status: 422 },
          )
        : { sessions: [] },
  })
  const user = userEvent.setup()
  renderWithClient(<AgentSessions />)
  await user.type(await screen.findByRole('textbox', { name: 'Name' }), 'claude')

  // Act
  await user.click(screen.getByRole('button', { name: 'Hand over' }))

  // Assert
  expect(await screen.findByText('nowhere to hand over')).toBeTruthy()
})

test('hands nothing over without a name', async () => {
  // Arrange
  const requests = handingOver([])
  const user = userEvent.setup()
  renderWithClient(<AgentSessions />)

  // Act
  await user.click(await screen.findByRole('button', { name: 'Hand over' }))

  // Assert
  expect(await screen.findByText('Name the agent session first.')).toBeTruthy()
  expect(requests.some((request) => request.method === 'POST')).toBe(false)
})

test('hands nothing over for longer than a day', async () => {
  // Arrange
  const requests = handingOver([])
  const user = userEvent.setup()
  renderWithClient(<AgentSessions />)
  await user.type(await screen.findByRole('textbox', { name: 'Name' }), 'claude')
  const hours = screen.getByRole('spinbutton', { name: 'Hours' })
  await user.clear(hours)
  await user.type(hours, '25')

  // Act
  await user.click(screen.getByRole('button', { name: 'Hand over' }))

  // Assert
  expect(await screen.findByText('An agent session lasts from 1 to 24 hours.')).toBeTruthy()
  expect(requests.some((request) => request.method === 'POST')).toBe(false)
})
