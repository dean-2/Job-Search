import { useEffect, useState } from 'react'
import type { FormEvent } from 'react'
import { ApiError, currentUser, health, login } from './api/client'
import type { Session } from './api/client'
import { Candidates } from './features/candidate/Candidates'

type Connection = 'checking' | 'connected' | 'unreachable'

export function App() {
  const [connection, setConnection] = useState<Connection>('checking')
  const [healthCheck, setHealthCheck] = useState(0)
  const [account, setAccount] = useState<{ username: string; expiresAt: number; session: Session }>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    const abort = new AbortController()
    const signal = AbortSignal.any([abort.signal, AbortSignal.timeout(5000)])
    void health(signal).then(
      () => setConnection('connected'),
      () => { if (!abort.signal.aborted) setConnection('unreachable') },
    )
    return () => abort.abort()
  }, [healthCheck])

  useEffect(() => {
    if (!account) return
    const timeout = window.setTimeout(() => {
      setAccount(undefined)
      setError('Your session expired. Sign in again.')
    }, Math.max(0, account.expiresAt - Date.now()))
    return () => window.clearTimeout(timeout)
  }, [account])

  async function signIn(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return
    const form = event.currentTarget
    const values = new FormData(form)
    setError('')
    setBusy(true)
    try {
      const session = await login(String(values.get('username')), String(values.get('password')))
      const expiresAt = Date.now() + session.expires_in * 1000
      setAccount({ username: await currentUser(session), expiresAt, session })
      form.reset()
    } catch (reason) {
      setError(reason instanceof ApiError && reason.status === 401
        ? 'Check your username and password.'
        : 'Could not sign in. Check the backend connection and try again.')
    } finally {
      setBusy(false)
    }
  }

  return (
    <main className={account ? 'shell workspace' : 'shell'}>
      <header className="brand">
        <span className="brand-mark" aria-hidden="true">J</span>
        <span>JobPilot</span>
      </header>
      <section className="panel" aria-labelledby="title">
        {account ? (
          <>
            <h1 id="title">Signed in</h1>
            <p className="account">{account.username}</p>
            <button type="button" onClick={() => setAccount(undefined)}>Sign out</button>
          </>
        ) : (
          <>
            <h1 id="title">Sign in</h1>
            <form onSubmit={signIn}>
              <label>Username<input name="username" autoComplete="username" required /></label>
              <label>Password<input name="password" type="password" autoComplete="current-password" required /></label>
              {error && <p className="error" role="alert">{error}</p>}
              <button disabled={busy} type="submit">{busy ? 'Signing in…' : 'Sign in'}</button>
            </form>
          </>
        )}
      </section>
      {account && <Candidates session={account.session} />}
      <footer className="status">
        <p role="status"><span className={`dot ${connection}`} /> Backend {connection}</p>
        {connection === 'unreachable' && (
          <button className="retry" type="button" onClick={() => {
            setConnection('checking')
            setHealthCheck((count) => count + 1)
          }}>Retry</button>
        )}
      </footer>
    </main>
  )
}
