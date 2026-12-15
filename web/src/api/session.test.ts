import { vi } from 'vitest'
import { adoptSession, sessionStorageKey } from './session.ts'

// at puts the page at address, as a browser opening it would.
function at(address: string): void {
  window.history.replaceState(null, '', address)
}

afterEach(() => {
  at('/')
  localStorage.removeItem(sessionStorageKey)
  vi.restoreAllMocks()
})

test('the page adopts the session its address carries, and takes it out of the address', () => {
  // Arrange
  at('/?tab=1#session=ABC234')

  // Act
  const session = adoptSession()

  // Assert
  expect(session).toBe('ABC234')
  expect(window.location.hash).toBe('')
  expect(window.location.search).toBe('?tab=1')
})

test('keeps the adopted session in sessionStorage and none in localStorage', () => {
  // Arrange
  at('/#session=ABC234')

  // Act
  adoptSession()

  // Assert
  expect(sessionStorage.getItem(sessionStorageKey)).toBe('ABC234')
  expect(localStorage.getItem(sessionStorageKey)).toBeNull()
})

test('a page reloaded at the bare address presents the session this tab kept', () => {
  // Arrange
  sessionStorage.setItem(sessionStorageKey, 'KEPT567')
  at('/')

  // Act
  const session = adoptSession()

  // Assert
  expect(session).toBe('KEPT567')
})

test('a session the address carries replaces the one kept', () => {
  // Arrange
  sessionStorage.setItem(sessionStorageKey, 'OLDRUN')
  at('/#session=NEWRUN')

  // Act
  const session = adoptSession()

  // Assert
  expect(session).toBe('NEWRUN')
  expect(sessionStorage.getItem(sessionStorageKey)).toBe('NEWRUN')
})

// Another tab, or this browser's storage from an earlier build, holds the
// session in no place this tab reads: only the printed address brings it.
test('a tab with nothing in its sessionStorage presents none', () => {
  // Arrange
  localStorage.setItem(sessionStorageKey, 'ELSEWHERE')
  at('/')

  // Act
  const session = adoptSession()

  // Assert
  expect(session).toBe('')
})

test('a page with none presents none', () => {
  // Act
  const session = adoptSession()

  // Assert
  expect(session).toBe('')
})

test('with storage blocked, the session the address carries is still adopted', () => {
  // Arrange
  vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
    throw new DOMException('blocked', 'SecurityError')
  })
  at('/#session=ABC234')

  // Act
  const session = adoptSession()

  // Assert
  expect(session).toBe('ABC234')
  expect(window.location.hash).toBe('')
})
