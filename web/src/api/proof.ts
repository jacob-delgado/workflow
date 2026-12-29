import { zProof } from './generated/zod.gen.ts'

// Standing is what answered at the page's address when the page asked it to
// prove it holds the page's session: the run that made it, something else,
// or nothing yet.
export type Standing = 'proved' | 'other' | 'unreachable'

// What the run keys its proof of the challenge with, before the challenge,
// so a proof is never one of anything else keyed with the session.
const proofContext = 'workflow-session-proof:'

// proofPatience is how long, in milliseconds, whatever answers at the page's
// address has to prove itself. The run answers at once; a listener that
// holds the proof back would keep the session on the page meanwhile, where a
// reload would hand it over, so one that takes longer is taken as no run.
const proofPatience = 5000

// proveServer asks whatever answers at the page's address to prove it holds
// token, without presenting it: it answers the HMAC of a challenge chosen
// afresh, keyed with the session, which only the run that made it can, within
// proofPatience. It is asked with fetch alone, past the client and its gate,
// which holds every other request back until it is answered.
export async function proveServer(token: string): Promise<Standing> {
  const giveUp = new AbortController()
  let timer: ReturnType<typeof setTimeout> | undefined
  const gaveUp = new Promise<Standing>((resolve) => {
    timer = setTimeout(() => {
      giveUp.abort()
      resolve('other')
    }, proofPatience)
  })

  try {
    return await Promise.race([askedToProve(token, giveUp.signal), gaveUp])
  } finally {
    clearTimeout(timer)
  }
}

// askedToProve is what answers at the page's address, asked to prove it
// holds token, until signal gives up on it.
async function askedToProve(token: string, signal: AbortSignal): Promise<Standing> {
  const challenge = randomChallenge()

  let answer: Response
  try {
    answer = await fetch(
      new Request(`/api/proof?challenge=${challenge}`, { cache: 'no-store', signal }),
    )
  } catch {
    return 'unreachable'
  }

  const proof = zProof.safeParse(await answer.json().catch(() => undefined))
  if (!answer.ok || !proof.success) {
    return 'other'
  }

  return proof.data.proof === (await proofOf(token, challenge)) ? 'proved' : 'other'
}

// randomChallenge is sixteen random bytes in lowercase hex.
function randomChallenge(): string {
  return hex(crypto.getRandomValues(new Uint8Array(16)))
}

// proofOf is the proof of challenge the run holding token answers.
async function proofOf(token: string, challenge: string): Promise<string> {
  const encoder = new TextEncoder()
  const key = await crypto.subtle.importKey(
    'raw',
    encoder.encode(token),
    { name: 'HMAC', hash: 'SHA-256' },
    false,
    ['sign'],
  )

  return hex(await crypto.subtle.sign('HMAC', key, encoder.encode(proofContext + challenge)))
}

// hex is bytes in lowercase hexadecimal.
function hex(bytes: ArrayBuffer | Uint8Array): string {
  return Array.from(new Uint8Array(bytes), (byte) => byte.toString(16).padStart(2, '0')).join('')
}
