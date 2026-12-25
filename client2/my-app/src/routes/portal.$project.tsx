import { createFileRoute } from '@tanstack/react-router'
import { useEffect, useState } from 'react'
import { BASE_URL } from '@/main'
import { useAuth } from '@/context/auth'
import { startSSO } from '@/utils/oidc'

export const Route = createFileRoute('/portal/$project')({
  component: PortalRoute,
})

function PortalRoute() {
  const { project } = Route.useParams()
  const { user } = useAuth()
  if (!/^[1-9]\d{0,9}$/.test(project)) return <p role="alert">Invalid project.</p>
  return <Portal key={project + '/' + (user?.id ?? '')} project={project} />
}

function Portal({ project }: { project: string }) {
  const { isAuthenticated, logout } = useAuth()
  const [page, setPage] = useState('')
  const [error, setError] = useState('')
  const [signIn, setSignIn] = useState(false)
  const [pending, setPending] = useState(false)

  useEffect(() => {
    const controller = new AbortController()
    const token = isAuthenticated && localStorage.getItem('auth-token')
    async function load() {
      try {
        const response = await fetch(BASE_URL + '/public/openapi/' + project, {
          headers: token ? { Authorization: 'Bearer ' + token } : {},
          cache: 'no-store', credentials: 'omit', redirect: 'error', signal: controller.signal,
        })
        if (response.status === 401 || response.status === 403) {
          setSignIn(true)
          if (token) setError('Use an SSO account with read access to this project.')
          return
        }
        if (response.status === 404) {
          setError('This API reference is unavailable.')
          return
        }
        if (!response.ok || response.headers.get('Content-Type')?.split(';')[0] !== 'text/html') {
          throw new Error('Invalid portal response')
        }
        const html = await response.text()
        if (!controller.signal.aborted) setPage(html)
      } catch {
        if (!controller.signal.aborted) setError('Could not load the API reference.')
      }
    }
    void load()
    return () => controller.abort()
  }, [project, isAuthenticated])

  async function login() {
    setPending(true)
    try {
      const target = await startSSO(BASE_URL, '/portal/' + project, sessionStorage)
      // The login callback expects no previous password session.
      if (isAuthenticated) logout()
      window.location.assign(target)
    } catch {
      setError('Single sign-on is unavailable. Contact your workspace administrator.')
      setPending(false)
    }
  }

  if (page) return <iframe className="portal-frame" title="API reference" sandbox="" referrerPolicy="no-referrer"
    style={{ width: '100%', height: '82vh', border: 0 }} srcDoc={page} />
  return <section className="auth-page"><div className="auth-card">
    <h1>API reference</h1>
    {error && <p role="alert">{error}</p>}
    {signIn ? <>
      {!error && <p>This project requires single sign-on.</p>}
      <button type="button" disabled={pending} onClick={login}>Sign in with SSO</button>
    </> : !error && <p role="status">Loading documentation…</p>}
  </div></section>
}
