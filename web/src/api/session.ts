import { create } from 'zustand'

// The key the session is kept under in this tab's sessionStorage, where the
// page finds it again on a reload. A tab opened afresh holds none and needs
// the printed address again, though one duplicated from this tab carries a
// copy, and a browser that restores its tabs may keep it on disk: a token
// that is of no use once its run ends, and that the page forgets once
// whatever answers at its address cannot prove it holds it.
export const sessionStorageKey = 'workflow-session'

// What the address `workflow --web` prints carries the session after, in its
// fragment, which a browser sends to no server.
const fragmentPrefix = '#session='

interface SessionState {
  // The session every request presents, or '' when the page holds none.
  token: string
  // Whether the server refused the session the page presented, or that it
  // presented none: every read and write is refused until the page is opened
  // at the address the running server printed.
  refused: boolean
  // Whether the run at the page's address is known to hold the session: true
  // as the page loads from it, false from the moment the event stream drops
  // until the run proves it holds the session again (snapshot.ts). While it
  // is false no request leaves the page (client.ts), since a run that stopped
  // no longer holds the address, and what listens there next would be handed
  // the session and whatever is typed into the page.
  proven: boolean
}

// The session this page presents to the server, and whether the server
// refused it. client.ts adopts the session as the page loads and marks a
// refusal from any answer; the shell says what to do about one.
export const useSessionStore = create<SessionState>(() => ({
  token: '',
  refused: false,
  proven: true,
}))

// whenProven answers true once the run at the page's address is known to hold
// the session, at once while it is, and false once the page has forgotten
// the session instead.
export function whenProven(): Promise<boolean> {
  const { proven, token } = useSessionStore.getState()
  if (proven || token === '') {
    return Promise.resolve(proven)
  }

  return new Promise((resolve) => {
    const unsubscribe = useSessionStore.subscribe((now) => {
      if (now.proven || now.token === '') {
        unsubscribe()
        resolve(now.proven)
      }
    })
  })
}

// forgetSession drops the session from the page and from this tab's
// sessionStorage, for good: what answers at the address could not prove it
// holds it, so the run that made it has stopped, and the page is no use until
// it is opened at the address a run prints.
export function forgetSession(): void {
  try {
    sessionStorage.removeItem(sessionStorageKey)
  } catch {
    // Blocked storage kept nothing to forget.
  }
  useSessionStore.setState({ token: '', proven: false })
}

// adoptSession takes the session the page's address carries, when it carries
// one: it keeps it in this tab's sessionStorage, and takes it out of the
// address bar, so it is not left on screen or in a link copied from there. It
// answers the session the page presents from now on: the one adopted, else
// the one this tab kept before a reload, else '' for none.
export function adoptSession(): string {
  const { hash, pathname, search } = window.location
  if (!hash.startsWith(fragmentPrefix)) {
    return kept()
  }

  const carried = hash.slice(fragmentPrefix.length)
  keep(carried)
  window.history.replaceState(window.history.state, '', pathname + search)

  return carried
}

// kept is the session this tab's sessionStorage holds, or '' when it holds
// none or cannot be read.
function kept(): string {
  try {
    return sessionStorage.getItem(sessionStorageKey) ?? ''
  } catch {
    return ''
  }
}

// keep stores session for this tab's reloads; storage that is blocked keeps
// it for this page alone.
function keep(session: string): void {
  try {
    sessionStorage.setItem(sessionStorageKey, session)
  } catch {
    // Blocked storage: this page still presents what it adopted.
  }
}
