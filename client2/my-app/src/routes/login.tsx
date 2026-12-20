import { createFileRoute, redirect } from '@tanstack/react-router'
import { useEffect, useRef, useState } from 'react'
import AcceptInvitation, { takeInvitation } from '@/components/generic/AcceptInvitation'
import { BASE_URL } from '@/main'
import { completeSSO, loginTarget, startSSO, UnlinkedIdentity } from '@/utils/oidc'

export const Route = createFileRoute('/login')({
  validateSearch: (search) => ({ redirect: loginTarget(search.redirect) }),
  beforeLoad: ({ context, search }) => {
    if (context.auth.isAuthenticated) throw redirect({ to: search.redirect })
  },
  component: LoginComponent,
})

function LoginComponent() {
  const { auth } = Route.useRouteContext()
  const { redirect } = Route.useSearch()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [isLoading, setIsLoading] = useState(false)
  const [error, setError] = useState('')

  const [samlEnabled, setSamlEnabled] = useState(false)
  const [enabled, setEnabled] = useState(false)
  const [signingIn, setSigningIn] = useState(false)
  const [invitation, setInvitation] = useState<string>()
  const [registered, setRegistered] = useState(false)
  const initialized = useRef(false)

  useEffect(() => {
    // React StrictMode mounts effects twice. The authorization code is single-use.
    if (initialized.current) return
    initialized.current = true
    const token = takeInvitation()
    if (token !== undefined) {
      setInvitation(token)
      return
    }
    const query = new URLSearchParams(window.location.search)
    if (query.has('code') || query.has('error') || query.has('state')) {
      window.history.replaceState(window.history.state, '', '/login')
      setSigningIn(true)
      completeSSO(BASE_URL, query, window.sessionStorage)
        .then(({ session, target }) => {
          auth.acceptSession(session)
          window.location.replace(target)
        })
        .catch(cause => {
          setSigningIn(false)
          setError(cause instanceof UnlinkedIdentity
            ? 'Your identity is not linked. Ask a workspace administrator to link your account.'
            : 'Single sign-on failed or expired. Try signing in again.')
        })
    }
    fetch(BASE_URL + '/sso', { cache: 'no-store', referrerPolicy: 'no-referrer' })
      .then(response => response.ok ? response.json() : null)
      .then(config => {
        setEnabled(config?.enabled === true)
        setSamlEnabled(config?.saml === true)
      })
      .catch(() => setEnabled(false))
  }, [auth])

  if (invitation !== undefined) return <AcceptInvitation token={invitation} onDone={() => {
    setInvitation(undefined)
    setRegistered(true)
  }}/>
  if (registered) return <section className="auth-page"><div className="auth-card">
    <h1>Account created</h1>
    <a href="/login?redirect=/projects">Sign in to your workspace</a>
  </div></section>

  const begin = async (saml = false) => {
    setError('')
    setSigningIn(true)
    try {
      window.location.assign(await startSSO(BASE_URL, redirect, window.sessionStorage, saml))
    } catch {
      setError('Single sign-on is unavailable. Try again or use your password.')
      setSigningIn(false)
    }
  }

  const handleSubmit = async (event: React.FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (signingIn || isLoading) return
    setIsLoading(true)
    setError('')

    try {
      await auth.login(username, password)
      window.location.assign(redirect)
    } catch {
      setError('Invalid username or password')
    } finally {
      setIsLoading(false)
    }
  }

  return (
    <section className="auth-page">
      <div className="auth-card">
        <span className="eyebrow">Welcome back</span>
        <h1>Sign in to SuperMock</h1>
        <p>Open your workspace and continue building against your mock APIs.</p>
        <form onSubmit={handleSubmit}>
          {error && <div className="auth-error" role="alert">{error}</div>}
          <label htmlFor="username">Username
            <input id="username" type="text" autoComplete="username" value={username} onChange={(event) => setUsername(event.target.value)} required />
          </label>
          <label htmlFor="password">Password
            <input id="password" type="password" autoComplete="current-password" value={password} onChange={(event) => setPassword(event.target.value)} required />
          </label>
          <button type="submit" disabled={isLoading || signingIn}>{isLoading ? 'Signing in…' : 'Sign in'}</button>
        </form>
        <a href={BASE_URL.replace(/\/api\/v1\/?$/, '') + '/sandboxes'}>Try public API sandboxes</a>
        {enabled && <button type="button" className="sso-action" onClick={() => begin()} disabled={isLoading || signingIn}>
          {signingIn ? 'Continuing…' : 'Sign in with SSO'}
        </button>}
        {samlEnabled && <button type="button" className="sso-action" onClick={() => begin(true)} disabled={isLoading || signingIn}>
          {signingIn ? 'Continuing…' : 'Sign in with SAML'}
        </button>}
      </div>
    </section>
  )
}
